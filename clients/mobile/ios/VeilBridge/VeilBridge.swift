// Veil iOS — host-app RN bridge.
//
// Sits in the React Native host app (NOT the NetworkExtension
// process) and talks to the PacketTunnelProvider through
// NETunnelProviderManager. The JS API exposed to React Native
// matches src/veil.js exactly:
//
//   start(configText, options) → install (if first run) and start the
//                       tunnel; options.ruDirect (default true) sends
//                       Russian sites around it
//   stop()            → stop the tunnel
//   metricsJson()     → ask the extension for metrics via
//                        sendProviderMessage
//   libraryVersion()  → ditto for version
//   readLog()         → { current, previous }: the extension's session
//                       log from the App Group container, read directly
//                       so it works while the extension is down
//   lastDisconnectError() → why the system last took the tunnel down
//   saveLogExport(text) → writes text to a temporary file, resolves
//                       its file:// URL for the share sheet
//   addListener / removeListeners → required by NativeEventEmitter
//
// Tunnel events are surfaced through NEVPNStatusDidChange
// notifications rather than a custom event channel — that gives us
// connect / disconnect transitions for free without having to wire
// a separate IPC.

import Foundation
import NetworkExtension
import React

@objc(VeilBridge)
final class VeilBridge: RCTEventEmitter {

    private static let tunnelDescription = "Veil"
    private static let providerBundleID = "org.veil.mobile.PacketTunnel"
    private static let appGroup = "group.org.veil.mobile"
    // The session log PacketTunnelProvider keeps in the App Group
    // container; libveil moves a full one to "<name>.1".
    private static let logFileName = "veil.log"
    // providerConfiguration keys PacketTunnelProvider reads.
    private static let configKey = "veil_config"
    private static let ruDirectKey = "ru_direct"
    private static let trafficOptionsKey = "traffic_options"

    private var hasObservers = false
    // The last NEVPNStatus seen, so a tunnel going down is told apart
    // from a manager settling into .disconnected while start saves it.
    private var lastStatus: NEVPNStatus = .disconnected

    override static func requiresMainQueueSetup() -> Bool { false }
    override func supportedEvents() -> [String]! { ["veil-event"] }
    override func startObserving() { hasObservers = true; subscribeStatus() }
    override func stopObserving()  { hasObservers = false; unsubscribeStatus() }

    /// Saves the config, the "Russian sites around the VPN" toggle and
    /// the traffic options (veil_set_traffic_options JSON) into the
    /// tunnel's providerConfiguration, then starts it. The settings
    /// live there, not in startVPNTunnel's options, because
    /// the system starts the tunnel without options too (from
    /// Settings, on demand, after a restart).
    @objc(start:options:resolver:rejecter:)
    func start(
        configText: String,
        options: NSDictionary?,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        loadOrCreateManager { result in
            switch result {
            case .failure(let err):
                reject("manager_load", "loading tunnel manager failed: \(err.localizedDescription)", err)
            case .success(let manager):
                guard let proto = manager.protocolConfiguration as? NETunnelProviderProtocol else {
                    reject("no_proto", "manager has no NETunnelProviderProtocol", nil)
                    return
                }
                var providerCfg = proto.providerConfiguration ?? [:]
                providerCfg[Self.configKey] = configText
                providerCfg[Self.ruDirectKey] = options?["ruDirect"] as? Bool ?? true
                providerCfg[Self.trafficOptionsKey] = options?["trafficOptions"] as? String ?? "{}"
                proto.providerConfiguration = providerCfg
                manager.protocolConfiguration = proto
                manager.isEnabled = true
                manager.saveToPreferences { saveErr in
                    if let saveErr = saveErr {
                        reject("save_pref", "saving tunnel preferences failed: \(saveErr.localizedDescription)", saveErr)
                        return
                    }
                    // saveToPreferences invalidates cached state; load
                    // again before starting so the freshly-written
                    // configuration takes effect.
                    manager.loadFromPreferences { loadErr in
                        if let loadErr = loadErr {
                            reject("reload_pref", "reload after save failed: \(loadErr.localizedDescription)", loadErr)
                            return
                        }
                        do {
                            try manager.connection.startVPNTunnel()
                            resolve(nil)
                        } catch {
                            reject("start", "startVPNTunnel failed: \(error.localizedDescription)", error)
                        }
                    }
                }
            }
        }
    }

    @objc(stop:rejecter:)
    func stop(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        loadOrCreateManager { result in
            switch result {
            case .failure(let err):
                reject("manager_load", err.localizedDescription, err)
            case .success(let manager):
                manager.connection.stopVPNTunnel()
                resolve(nil)
            }
        }
    }

    @objc(metricsJson:rejecter:)
    func metricsJson(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        sendProviderMessage("metrics".data(using: .utf8) ?? Data(), resolve: resolve, reject: reject)
    }

    @objc(libraryVersion:rejecter:)
    func libraryVersion(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        sendProviderMessage("version".data(using: .utf8) ?? Data(), resolve: resolve, reject: reject)
    }

    @objc(readLog:rejecter:)
    func readLog(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        guard let dir = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: Self.appGroup) else {
            reject("no_app_group", "the App Group container is unavailable", nil)
            return
        }
        let current = dir.appendingPathComponent(Self.logFileName)
        // A missing file reads as "" and a line cut short by a killed
        // extension decodes lossily rather than failing the export.
        let read = { (url: URL) in (try? Data(contentsOf: url)).map { String(decoding: $0, as: UTF8.self) } ?? "" }
        resolve(["current": read(current), "previous": read(current.appendingPathExtension("1"))])
    }

    /// Looks the tunnel up without creating one, so exporting before
    /// the first connect does not ask for VPN permission.
    @objc(lastDisconnectError:rejecter:)
    func lastDisconnectError(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        NETunnelProviderManager.loadAllFromPreferences { managers, err in
            if let err = err {
                reject("manager_load", err.localizedDescription, err)
                return
            }
            guard let manager = managers?.first(where: Self.isVeilTunnel) else {
                resolve("")
                return
            }
            manager.connection.fetchLastDisconnectError { error in
                guard let error = error as NSError? else {
                    resolve("")
                    return
                }
                resolve("\(error.localizedDescription) (\(error.domain) \(error.code))")
            }
        }
    }

    @objc(saveLogExport:resolver:rejecter:)
    func saveLogExport(
        text: String,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("veil-log.txt")
        do {
            try text.write(to: url, atomically: true, encoding: .utf8)
            resolve(url.absoluteString)
        } catch {
            reject("log_export", "writing the log export failed: \(error.localizedDescription)", error)
        }
    }

    // --- internals ---

    private static func isVeilTunnel(_ manager: NETunnelProviderManager) -> Bool {
        (manager.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerBundleID
    }

    private func sendProviderMessage(
        _ data: Data,
        resolve: @escaping RCTPromiseResolveBlock,
        reject: @escaping RCTPromiseRejectBlock
    ) {
        loadOrCreateManager { result in
            switch result {
            case .failure(let err):
                reject("manager_load", err.localizedDescription, err)
            case .success(let manager):
                guard let session = manager.connection as? NETunnelProviderSession else {
                    reject("no_session", "manager.connection is not NETunnelProviderSession", nil)
                    return
                }
                do {
                    try session.sendProviderMessage(data) { reply in
                        let s = reply.flatMap { String(data: $0, encoding: .utf8) }
                        resolve(s ?? #"{"running":false}"#)
                    }
                } catch {
                    reject("provider_msg", error.localizedDescription, error)
                }
            }
        }
    }

    private func loadOrCreateManager(_ completion: @escaping (Result<NETunnelProviderManager, Error>) -> Void) {
        NETunnelProviderManager.loadAllFromPreferences { managers, err in
            if let err = err {
                completion(.failure(err))
                return
            }
            // Pick the first manager pointing at our extension; if
            // none exists yet, create one. The host app installs at
            // most one Veil tunnel manager.
            if let existing = managers?.first(where: Self.isVeilTunnel) {
                completion(.success(existing))
                return
            }
            let mgr = NETunnelProviderManager()
            let proto = NETunnelProviderProtocol()
            proto.providerBundleIdentifier = Self.providerBundleID
            proto.serverAddress = "veil"
            proto.providerConfiguration = [:]
            mgr.protocolConfiguration = proto
            mgr.localizedDescription = Self.tunnelDescription
            mgr.isEnabled = true
            mgr.saveToPreferences { saveErr in
                if let saveErr = saveErr {
                    completion(.failure(saveErr))
                    return
                }
                mgr.loadFromPreferences { reloadErr in
                    if let reloadErr = reloadErr {
                        completion(.failure(reloadErr))
                    } else {
                        completion(.success(mgr))
                    }
                }
            }
        }
    }

    private func subscribeStatus() {
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(statusChanged(_:)),
            name: .NEVPNStatusDidChange,
            object: nil
        )
    }

    private func unsubscribeStatus() {
        NotificationCenter.default.removeObserver(self, name: .NEVPNStatusDidChange, object: nil)
    }

    @objc private func statusChanged(_ note: Notification) {
        guard hasObservers, let conn = note.object as? NEVPNConnection else { return }
        let wasUp = lastStatus != .disconnected && lastStatus != .invalid
        lastStatus = conn.status
        // Map NEVPNStatus → libveil VeilEventType so the JS layer
        // reads it like the libveil event channel (src/tunnelStatus.js).
        // A tunnel that was up going down is STOPPED (6); a message
        // would make it a failure.
        let kind: Int
        let message: String
        switch conn.status {
        case .invalid:       kind = wasUp ? 6 : 0; message = "tunnel manager invalid"
        case .disconnected:  kind = wasUp ? 6 : 0; message = ""
        case .connecting:    kind = 0; message = "connecting"
        case .connected:     kind = 1; message = "connected"
        case .reasserting:   kind = 0; message = "reasserting"
        case .disconnecting: kind = 0; message = "disconnecting"
        @unknown default:    kind = 3; message = "unknown VPN status"
        }
        if kind == 0 { return } // intermediate; skip
        sendEvent(withName: "veil-event", body: [
            "type":      kind,
            "message":   message,
            "transport": "NetworkExtension",
            "remote":    "",
            "bytes_tx":  0,
            "bytes_rx":  0,
        ])
    }
}
