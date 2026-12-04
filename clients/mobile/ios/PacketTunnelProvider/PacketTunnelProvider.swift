// Veil iOS — PacketTunnelProvider.
//
// Runs in its own process (the NetworkExtension target) and owns
// the packet tunnel + the libveil session for the duration of the
// VPN connection. The host app (the React Native UI) talks to this
// provider through NETunnelProviderManager messages.
//
// libveil is linked statically into the extension (Libveil.xcframework).
// The `VeilSession` wrapper in VeilSession.swift calls into the
// C ABI declared by `core/pkg/cgo/include/veil.h`. The bridging
// header `Veil-Bridging-Header.h` re-exports the C symbols so
// Swift can call them directly.
//
// Every start points libveil's session log at veil.log in the App
// Group container, so it outlives this process and the app can export
// it. Besides core's own lines it gets the tunnel's lifecycle steps,
// stop reasons, core events and the memory footprint every 10 s.

import NetworkExtension
import os.log

class PacketTunnelProvider: NEPacketTunnelProvider {

    // The App Group container and the session log's file name in it;
    // VeilBridge.swift in the app reads the same file to export it.
    private static let appGroup = "group.org.veil.mobile"
    private static let logFileName = "veil.log"

    private let log = OSLog(subsystem: "org.veil.mobile.PacketTunnel", category: "tunnel")
    private var session: VeilSession?
    private var memoryTimer: DispatchSourceTimer?

    override func startTunnel(
        options: [String : NSObject]?,
        completionHandler: @escaping (Error?) -> Void
    ) {
        openSessionLog()
        VeilSession.log("tunnel: start")
        startMemoryLog()
        let fail = { [weak self] (error: Error) in
            VeilSession.log("tunnel: start failed: \(error.localizedDescription)")
            self?.stopMemoryLog()
            completionHandler(error)
        }

        // The host app passes the YAML/JSON config text inside the
        // protocol's providerConfiguration dictionary under the
        // key "veil_config", and the "Russian sites around the VPN"
        // toggle under "ru_direct" (on unless the app saved false), and
        // the traffic options under "traffic_options" (off if absent).
        guard
            let proto = self.protocolConfiguration as? NETunnelProviderProtocol,
            let providerCfg = proto.providerConfiguration,
            let configText = providerCfg["veil_config"] as? String
        else {
            fail(VeilError.missingConfig)
            return
        }
        let ruDirect = providerCfg["ru_direct"] as? Bool ?? true
        let trafficOptions = providerCfg["traffic_options"] as? String ?? "{}"

        // Standard packet-tunnel network settings: full-tunnel /0
        // routes, 10.42.0.2/24 intra-tunnel address, 1.1.1.1 DNS.
        // Tweak per deployment if you need split tunnel behaviour.
        let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "127.0.0.1")
        settings.ipv4Settings = NEIPv4Settings(
            addresses: ["10.42.0.2"],
            subnetMasks: ["255.255.255.0"]
        )
        settings.ipv4Settings?.includedRoutes = [NEIPv4Route.default()]
        settings.dnsSettings = NEDNSSettings(servers: ["1.1.1.1", "9.9.9.9"])
        settings.mtu = 1380

        setTunnelNetworkSettings(settings) { [weak self] error in
            if let error = error {
                fail(error)
                return
            }
            VeilSession.log("tunnel: network settings applied")
            do {
                let s = try VeilSession.start(
                    configText: configText,
                    directRules: ruDirect ? .russia : nil,
                    trafficOptions: trafficOptions,
                    onEvent: { [weak self] kind, ev in
                        self?.forwardEvent(kind: kind, json: ev)
                    },
                    onEmit: { [weak self] data, proto in
                        // libveil produced an outbound IP packet;
                        // hand it to NEPacketTunnelFlow which will
                        // surface it to the OS.
                        self?.packetFlow.writePackets([data], withProtocols: [proto])
                    }
                )
                self?.session = s
                self?.startReadingPackets()
                VeilSession.log("tunnel: core started")
                completionHandler(nil)
            } catch {
                fail(error)
            }
        }
    }

    override func stopTunnel(
        with reason: NEProviderStopReason,
        completionHandler: @escaping () -> Void
    ) {
        VeilSession.log("tunnel: stop, reason: \(reason.name)")
        stopMemoryLog()
        session?.stop()
        session = nil
        VeilSession.log("tunnel: stopped")
        completionHandler()
    }

    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)?) {
        // Allows the host app to query metrics + library version
        // through NETunnelProviderSession.sendProviderMessage. The
        // wire shape is a tiny tag-byte + JSON; matches the keys in
        // the React Native bridge.
        guard let cmd = String(data: messageData, encoding: .utf8) else {
            completionHandler?(nil); return
        }
        switch cmd {
        case "metrics":
            let json = session?.metricsJson() ?? #"{"running":false}"#
            completionHandler?(json.data(using: .utf8))
        case "version":
            let json = VeilSession.libraryVersion()
            completionHandler?(json.data(using: .utf8))
        default:
            completionHandler?(nil)
        }
    }

    private func startReadingPackets() {
        // The packet flow is: read IP packets from packetFlow,
        // hand them to libveil's TUN-side ingestion entry point
        // (to be added in core/pkg/cgo/ne_ios.go), and write back
        // any packets libveil produces. Phase 4.6 v0 lands the
        // skeleton; the actual packetFlow ↔ libveil pump connects
        // up alongside the iOS-specific cgo entry point.
        packetFlow.readPackets { [weak self] packets, protocols in
            guard let self = self else { return }
            self.session?.writePackets(packets, protocols: protocols)
            self.startReadingPackets()
        }
    }

    private func forwardEvent(kind: Int32, json: String) {
        os_log("event: %{public}@", log: log, type: .info, json)
        // Traffic events tick every second; the metrics carry those counters.
        if kind != Int32(VEIL_EVENT_TRAFFIC.rawValue) {
            VeilSession.log("core event: \(json)")
        }
    }

    /// Points libveil's session log at the App Group container. At
    /// every start, because libveil rotates a full file only on open.
    private func openSessionLog() {
        guard let dir = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: Self.appGroup) else {
            os_log("App Group container unavailable; the session log stays in memory", log: log, type: .error)
            return
        }
        if !VeilSession.setLogPath(dir.appendingPathComponent(Self.logFileName).path) {
            os_log("session log file: %{public}@", log: log, type: .error, VeilSession.lastError())
        }
    }

    /// Logs the memory footprint now and every 10 s until stopMemoryLog.
    private func startMemoryLog() {
        let timer = DispatchSource.makeTimerSource(queue: .global(qos: .utility))
        timer.schedule(deadline: .now(), repeating: .seconds(10))
        timer.setEventHandler { Self.logMemoryFootprint() }
        timer.resume()
        memoryTimer = timer
    }

    private func stopMemoryLog() {
        memoryTimer?.cancel()
        memoryTimer = nil
    }

    /// The extension's physical footprint: the figure iOS holds against
    /// the extension's memory limit (about 50 MB) before killing it.
    private static func logMemoryFootprint() {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
        let kr = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        guard kr == KERN_SUCCESS else {
            VeilSession.log("memory: task_info failed (\(kr))")
            return
        }
        VeilSession.log(String(format: "memory: phys_footprint %.1f MiB", Double(info.phys_footprint) / 1_048_576))
    }
}

private extension NEProviderStopReason {
    /// The reason's name, for the session log.
    var name: String {
        switch self {
        case .none:                       return "none"
        case .userInitiated:              return "user initiated"
        case .providerFailed:             return "provider failed"
        case .noNetworkAvailable:         return "no network available"
        case .unrecoverableNetworkChange: return "unrecoverable network change"
        case .providerDisabled:           return "provider disabled"
        case .authenticationCanceled:     return "authentication canceled"
        case .configurationFailed:        return "configuration failed"
        case .idleTimeout:                return "idle timeout"
        case .configurationDisabled:      return "configuration disabled"
        case .configurationRemoved:       return "configuration removed"
        case .superceded:                 return "superseded by another VPN"
        case .userLogout:                 return "user logout"
        case .userSwitch:                 return "user switch"
        case .connectionFailed:           return "connection failed"
        case .sleep:                      return "sleep"
        case .appUpdate:                  return "app update"
        @unknown default:                 return "code \(rawValue)"
        }
    }
}

// VeilError is declared in VeilSession.swift.
