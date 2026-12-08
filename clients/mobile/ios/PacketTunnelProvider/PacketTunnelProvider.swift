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
// Packets do not go through packetFlow: once the network settings are
// applied, the extension finds the tunnel's utun socket and libveil
// reads and writes it directly, as WireGuard for iOS does.
//
// The tunnel reports "connected" to the system only once core
// reports the server handshake. A session that ends on its own
// (VEIL_EVENT_STOPPED) fails a start still waiting for it or cancels
// the tunnel, so it never stays up while dropping traffic; core ends a
// session that gets no handshake in time (handshakeTimeout in
// core/pkg/cgo/veil.go). Either way the
// error carries core's text, which is also left in the App Group for
// the app. Core events wait in a queue the app drains once a second
// with the "events" message. A session the user's device limit holds
// stays up and keeps the tunnel's routes, carrying nothing, until the
// user removes a device or disconnects: no server event lifts the
// tunnel. The app lists and removes devices through the session with
// the "devices" and "remove-device:<id>" messages.
//
// Every start points libveil's session log at veil.log in the App
// Group container, so it outlives this process and the app can export
// it. Besides core's own lines it gets the tunnel's lifecycle steps,
// stop reasons, core events and the memory footprint: every 10 s, and
// within a second of each 1 MiB step, so a climb to the system's limit
// shows before the process is killed.

import NetworkExtension
import os.log

class PacketTunnelProvider: NEPacketTunnelProvider {

    // The App Group container and the files this extension leaves in
    // it for the app (VeilBridge.swift reads the same names): the
    // session log, and why the tunnel last ended on its own.
    private static let appGroup = "group.org.veil.mobile"
    private static let logFileName = "veil.log"
    private static let stopReasonFileName = "veil.stop-reason"
    private static let errorDomain = "org.veil.mobile.PacketTunnel"
    // Core events kept for the app; the oldest go first.
    private static let maxQueuedEvents = 64
    // The app's message removing a device: this prefix, then the device ID.
    private static let removeDevicePrefix = "remove-device:"

    private let log = OSLog(subsystem: "org.veil.mobile.PacketTunnel", category: "tunnel")
    private var memoryTimer: DispatchSourceTimer?
    // The fields below change on `queue` only, which serialises the
    // system's calls, the app's messages and core's events.
    private let queue = DispatchQueue(label: "org.veil.mobile.PacketTunnel.state")
    private var session: VeilSession?
    // startTunnel's completion, held until core reports the handshake.
    private var pendingStart: ((Error?) -> Void)?
    // Core events (JSON) the app has not drained yet, oldest first;
    // each traffic tick replaces the one before it.
    private var queuedEvents: [String] = []
    private var latestTraffic: String?

    override func startTunnel(
        options: [String : NSObject]?,
        completionHandler: @escaping (Error?) -> Void
    ) {
        queue.async { self.start(completionHandler) }
    }

    /// Applies the network settings and starts libveil. completionHandler
    /// waits for core's handshake (see handle(kind:json:)).
    private func start(_ completionHandler: @escaping (Error?) -> Void) {
        openSessionLog()
        removeStopReason()
        VeilSession.log("tunnel: start")
        startMemoryLog()
        pendingStart = completionHandler

        // The host app passes the YAML/JSON config text inside the
        // protocol's providerConfiguration dictionary under the
        // key "veil_config", and the "Russian sites around the VPN"
        // toggle under "ru_direct" (on unless the app saved false), and
        // the traffic options under "traffic_options" (off if absent),
        // and this device under "device" (none if absent).
        guard
            let proto = self.protocolConfiguration as? NETunnelProviderProtocol,
            let providerCfg = proto.providerConfiguration,
            let configText = providerCfg["veil_config"] as? String
        else {
            end(VeilError.missingConfig.localizedDescription)
            return
        }
        let ruDirect = providerCfg["ru_direct"] as? Bool ?? true
        let trafficOptions = providerCfg["traffic_options"] as? String ?? "{}"
        let device = providerCfg["device"] as? String ?? ""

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
        // libveil's netstack MTU (mobile.MTU in core/internal/mobile).
        settings.mtu = 1380

        setTunnelNetworkSettings(settings) { [weak self] error in
            self?.queue.async { [weak self] in
                // A stop that came in meanwhile has completed the start.
                guard let self = self, self.pendingStart != nil else { return }
                if let error = error {
                    self.end(error.localizedDescription)
                    return
                }
                VeilSession.log("tunnel: network settings applied")
                self.startSession(configText: configText, ruDirect: ruDirect, trafficOptions: trafficOptions, device: device)
            }
        }
    }

    private func startSession(configText: String, ruDirect: Bool, trafficOptions: String, device: String) {
        guard let tunFD = Self.utunFileDescriptor() else {
            end(VeilError.noTunnelSocket.localizedDescription)
            return
        }
        do {
            session = try VeilSession.start(
                configText: configText,
                directRules: ruDirect ? .russia : nil,
                trafficOptions: trafficOptions,
                device: device,
                tunFD: tunFD,
                onEvent: { [weak self] kind, json in
                    self?.queue.async { self?.handle(kind: kind, json: json) }
                }
            )
        } catch {
            end(error.localizedDescription)
            return
        }
        VeilSession.log("tunnel: core started, waiting for the handshake")
    }

    /// The file descriptor of this tunnel's utun socket: the open
    /// descriptor whose UTUN_OPT_IFNAME, an option of the
    /// com.apple.net.utun_control socket, names a utun interface.
    /// WireGuard for iOS reads the name the same way. The iOS SDK lacks
    /// both constants: SYSPROTO_CONTROL (<sys/kern_control.h>) and
    /// UTUN_OPT_IFNAME (<net/if_utun.h>) are 2.
    private static func utunFileDescriptor() -> Int32? {
        var name = [CChar](repeating: 0, count: Int(IFNAMSIZ))
        return name.withUnsafeMutableBufferPointer { buffer -> Int32? in
            guard let base = buffer.baseAddress else { return nil }
            for fd: Int32 in 0...1024 {
                var length = socklen_t(buffer.count)
                if getsockopt(fd, 2 /* SYSPROTO_CONTROL */, 2 /* UTUN_OPT_IFNAME */, base, &length) == 0,
                   String(cString: base).hasPrefix("utun") {
                    return fd
                }
            }
            return nil
        }
    }

    override func stopTunnel(
        with reason: NEProviderStopReason,
        completionHandler: @escaping () -> Void
    ) {
        queue.async {
            VeilSession.log("tunnel: stop, reason: \(reason.name)")
            self.takePendingStart()?(Self.tunnelError("The tunnel was stopped before it connected"))
            self.tearDown()
            VeilSession.log("tunnel: stopped")
            completionHandler()
        }
    }

    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)?) {
        // The host app's NETunnelProviderSession.sendProviderMessage:
        // "metrics" (veil_get_metrics JSON), "version" (libveil's),
        // "events" (see drainEvents), or a device request (see
        // deviceReply).
        guard let cmd = String(data: messageData, encoding: .utf8) else {
            completionHandler?(nil); return
        }
        if cmd == "devices" || cmd.hasPrefix(Self.removeDevicePrefix) {
            // A device request waits up to 15 s for the node: off `queue`,
            // so core's events and a stop are not held up behind it.
            queue.async {
                let session = self.session
                DispatchQueue.global(qos: .userInitiated).async {
                    // No reply without a session: the app reads that as "not connected".
                    completionHandler?(session.map { Data(Self.deviceReply(cmd, $0).utf8) })
                }
            }
            return
        }
        queue.async {
            let reply: String?
            switch cmd {
            case "metrics": reply = self.session?.metricsJson() ?? #"{"running":false}"#
            case "version": reply = VeilSession.libraryVersion()
            case "events":  reply = self.drainEvents()
            default:        reply = nil
            }
            completionHandler?(reply.map { Data($0.utf8) })
        }
    }

    /// The answer to a device request: the device list (veil_list_devices
    /// JSON) for "devices", {} once "remove-device:<id>" removed it, or
    /// {"error": reason}.
    private static func deviceReply(_ cmd: String, _ session: VeilSession) -> String {
        do {
            if cmd == "devices" { return try session.listDevices() }
            try session.removeDevice(String(cmd.dropFirst(removeDevicePrefix.count)))
            return "{}"
        } catch {
            return errorReply(error.localizedDescription)
        }
    }

    private static func errorReply(_ reason: String) -> String {
        guard let data = try? JSONSerialization.data(withJSONObject: ["error": reason]) else { return #"{"error":""}"# }
        return String(decoding: data, as: UTF8.self)
    }

    /// A core event: logged and queued for the app. CONNECTED completes
    /// the start, STOPPED ends the tunnel with core's text. Traffic
    /// ticks are kept only as the latest counters. A profile update's
    /// message is the user's link, key included: it goes to the app and
    /// is logged by its type only.
    private func handle(kind: Int32, json: String) {
        // Events still in flight from a session already torn down.
        guard session != nil else { return }
        if kind == Int32(VEIL_EVENT_TRAFFIC.rawValue) {
            latestTraffic = json
            return
        }
        let logged = kind == Int32(VEIL_EVENT_PROFILE_UPDATE.rawValue) ? "profile update" : json
        os_log("event: %{public}@", log: log, type: .info, logged)
        VeilSession.log("core event: \(logged)")
        queuedEvents.append(json)
        if queuedEvents.count > Self.maxQueuedEvents {
            queuedEvents.removeFirst()
        }
        switch kind {
        case Int32(VEIL_EVENT_CONNECTED.rawValue):
            if let start = takePendingStart() {
                VeilSession.log("tunnel: connected")
                start(nil)
            }
        case Int32(VEIL_EVENT_STOPPED.rawValue):
            end(Self.message(of: json))
        default:
            break
        }
    }

    /// The queued core events as a JSON array, oldest first and the
    /// latest traffic tick last, for the app to emit as veil-event;
    /// empties the queue.
    private func drainEvents() -> String {
        let events = queuedEvents + [latestTraffic].compactMap { $0 }
        queuedEvents = []
        latestTraffic = nil
        return "[\(events.joined(separator: ","))]"
    }

    /// Takes the tunnel down on its own because of reason, which the
    /// app shows: a start still waiting for the handshake fails, a
    /// running tunnel is cancelled (the system then calls stopTunnel).
    /// reason also goes to the App Group, where the app reads it once
    /// this process is gone.
    private func end(_ reason: String) {
        VeilSession.log("tunnel: ending: \(reason)")
        writeStopReason(reason)
        let error = Self.tunnelError(reason)
        guard let start = takePendingStart() else {
            cancelTunnelWithError(error)
            return
        }
        tearDown()
        start(error)
    }

    /// The held start completion, at most once.
    private func takePendingStart() -> ((Error?) -> Void)? {
        defer { pendingStart = nil }
        return pendingStart
    }

    private func tearDown() {
        stopMemoryLog()
        session?.stop()
        session = nil
    }

    /// An error with reason as its text. The app reads it through
    /// fetchLastDisconnectError, which keeps an NSError's description
    /// but not one a Swift error computes.
    private static func tunnelError(_ reason: String) -> NSError {
        NSError(domain: errorDomain, code: 1, userInfo: [NSLocalizedDescriptionKey: reason])
    }

    /// An event's "message", or "" without one.
    private static func message(of json: String) -> String {
        let event = (try? JSONSerialization.jsonObject(with: Data(json.utf8))) as? [String: Any]
        return event?["message"] as? String ?? ""
    }

    private static var container: URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup)
    }

    private func writeStopReason(_ reason: String) {
        guard let url = Self.container?.appendingPathComponent(Self.stopReasonFileName) else { return }
        do {
            try reason.write(to: url, atomically: true, encoding: .utf8)
        } catch {
            VeilSession.log("tunnel: saving the stop reason failed: \(error.localizedDescription)")
        }
    }

    /// Forgets the last session's stop reason; a missing file is fine.
    private func removeStopReason() {
        guard let url = Self.container?.appendingPathComponent(Self.stopReasonFileName) else { return }
        try? FileManager.default.removeItem(at: url)
    }

    /// Points libveil's session log at the App Group container; done at
    /// every start, as the extension may run in a new process.
    private func openSessionLog() {
        guard let dir = Self.container else {
            os_log("App Group container unavailable; the session log stays in memory", log: log, type: .error)
            return
        }
        if !VeilSession.setLogPath(dir.appendingPathComponent(Self.logFileName).path) {
            os_log("session log file: %{public}@", log: log, type: .error, VeilSession.lastError())
        }
    }

    /// Samples the memory footprint every second until stopMemoryLog and
    /// logs it at the first sample, every 10 s, and whenever it has moved
    /// 1 MiB from the last figure logged.
    private func startMemoryLog() {
        let timer = DispatchSource.makeTimerSource(queue: .global(qos: .utility))
        timer.schedule(deadline: .now(), repeating: .seconds(1))
        var logged: (bytes: UInt64, at: Date)?
        timer.setEventHandler {
            guard let bytes = Self.memoryFootprint() else { return }
            let now = Date()
            if let last = logged,
               now.timeIntervalSince(last.at) < 10,
               (bytes > last.bytes ? bytes - last.bytes : last.bytes - bytes) < 1_048_576 {
                return
            }
            logged = (bytes, now)
            VeilSession.log(String(format: "memory: phys_footprint %.1f MiB", Double(bytes) / 1_048_576))
        }
        timer.resume()
        memoryTimer = timer
    }

    private func stopMemoryLog() {
        memoryTimer?.cancel()
        memoryTimer = nil
    }

    /// The extension's physical footprint in bytes: the figure iOS holds
    /// against the extension's memory limit (about 50 MB) before killing
    /// it. Nil, with the failure logged, when the kernel will not say.
    private static func memoryFootprint() -> UInt64? {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
        let kr = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        guard kr == KERN_SUCCESS else {
            VeilSession.log("memory: task_info failed (\(kr))")
            return nil
        }
        return info.phys_footprint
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
