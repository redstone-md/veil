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
//   lastDisconnectError() → why the tunnel last went down: the reason
//                       the extension left in the App Group, else the
//                       system's last disconnect error
//   saveLogExport(text) → writes text to a temporary file, resolves
//                       its file:// URL for the share sheet
//   devices()         → the user's devices (veil_list_devices JSON),
//                       asked of the running session via the extension
//   removeDevice(deviceId, signOut) → frees that device's slot; signOut
//                       (this device) ends the session, STOPPED follows,
//                       and the saved config goes once the tunnel is down
//   updateStart(configText, trafficOptions) → a profile update's link
//                       and options for the next start, once the tunnel
//                       is down
//   addListener / removeListeners → required by NativeEventEmitter
//
// veil-event carries core's own events, as on Android: while the
// tunnel is up or coming up, the bridge drains the ones the extension
// queued with the "events" provider message once a second. When the
// tunnel goes down without a stop from JS, the bridge sends STOPPED
// itself with lastDisconnectError's text.

import Foundation
import NetworkExtension
import React
import Security

@objc(VeilBridge)
final class VeilBridge: RCTEventEmitter {

    private static let tunnelDescription = "Veil"
    private static let providerBundleID = "org.veil.mobile.PacketTunnel"
    private static let appGroup = "group.org.veil.mobile"
    // The session log PacketTunnelProvider keeps in the App Group
    // container; libveil moves a full one to "<name>.1".
    private static let logFileName = "veil.log"
    // Why the tunnel last ended on its own, as PacketTunnelProvider
    // leaves it in the App Group container.
    private static let stopReasonFileName = "veil.stop-reason"
    // providerConfiguration keys PacketTunnelProvider reads.
    private static let configKey = "veil_config"
    private static let ruDirectKey = "ru_direct"
    private static let trafficOptionsKey = "traffic_options"
    private static let deviceKey = "device"
    // veil.h VEIL_EVENT_STOPPED.
    private static let eventStopped = 6
    // A device call's rejection code with no session to ask (src/veil.js NOT_CONNECTED).
    private static let notConnected = "not_connected"

    private var hasObservers = false
    // The tunnel's status tracking below runs on the main queue.
    // The last NEVPNStatus seen, so a tunnel going down is told apart
    // from a manager settling into .disconnected while start saves it.
    private var lastStatus: NEVPNStatus = .disconnected
    // The tunnel's connection, which the event drain asks.
    private var connection: NETunnelProviderSession?
    private var eventDrain: DispatchSourceTimer?
    // JS stopped the tunnel that is going down, so its end is no STOPPED.
    private var stopRequested = false
    // Edits to the tunnel's providerConfiguration (NSNull removes a key)
    // that wait for the tunnel to be down: the next start, whoever makes
    // it, reads them, and a running tunnel's configuration is left alone.
    // They stay queued until a save takes them, so a failed one is tried
    // again on the next edit or the next time the tunnel goes down.
    private var pendingConfig: [String: Any] = [:]
    // Bumped by every edit, so a save tells whether more came meanwhile.
    private var pendingRevision = 0
    // A save of pendingConfig is running; one at a time.
    private var savingConfig = false

    override static func requiresMainQueueSetup() -> Bool { false }
    override func supportedEvents() -> [String]! { ["veil-event"] }

    override func startObserving() {
        hasObservers = true
        subscribeStatus()
        // A tunnel already up when the app launches sends no status
        // change; pick it up from the saved manager.
        NETunnelProviderManager.loadAllFromPreferences { managers, _ in
            guard let conn = managers?.first(where: Self.isVeilTunnel)?.connection as? NETunnelProviderSession else { return }
            DispatchQueue.main.async { self.track(conn) }
        }
    }

    override func stopObserving() {
        hasObservers = false
        unsubscribeStatus()
        DispatchQueue.main.async { self.stopDrainingEvents() }
    }

    /// Saves the config, the "Russian sites around the VPN" toggle, the
    /// traffic options (veil_set_traffic_options JSON) and this device
    /// (DeviceIdentity) into the tunnel's providerConfiguration, then
    /// starts it. The settings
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
                // This start's settings replace any edit still waiting.
                DispatchQueue.main.async { self.pendingConfig = [:] }
                var providerCfg = proto.providerConfiguration ?? [:]
                providerCfg[Self.configKey] = configText
                providerCfg[Self.ruDirectKey] = options?["ruDirect"] as? Bool ?? true
                providerCfg[Self.trafficOptionsKey] = options?["trafficOptions"] as? String ?? "{}"
                providerCfg[Self.deviceKey] = DeviceIdentity.json()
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
                DispatchQueue.main.async {
                    if !Self.isDown(manager.connection.status) { self.stopRequested = true }
                    manager.connection.stopVPNTunnel()
                    resolve(nil)
                }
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
        guard let current = Self.containerFile(Self.logFileName) else {
            reject("no_app_group", "the App Group container is unavailable", nil)
            return
        }
        // A missing file reads as "" and a line cut short by a killed
        // extension decodes lossily rather than failing the export.
        let read = { (url: URL) in (try? Data(contentsOf: url)).map { String(decoding: $0, as: UTF8.self) } ?? "" }
        resolve(["current": read(current), "previous": read(current.appendingPathExtension("1"))])
    }

    @objc(lastDisconnectError:rejecter:)
    func lastDisconnectError(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        Self.findManager(reject: reject) { manager in
            guard let manager = manager else {
                resolve("")
                return
            }
            Self.disconnectReason(of: manager.connection) { resolve($0) }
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

    @objc(devices:rejecter:)
    func devices(_ resolve: @escaping RCTPromiseResolveBlock, rejecter reject: @escaping RCTPromiseRejectBlock) {
        askSession("devices", resolve: resolve, reject: reject)
    }

    /// Frees deviceId's slot. signOut: it is this phone, so the saved
    /// config goes once the session has ended, and a start iOS makes on
    /// its own (from Settings) cannot dial again and take the slot back.
    /// A removal the session refuses keeps it.
    @objc(removeDevice:signOut:resolver:rejecter:)
    func removeDevice(
        deviceId: String,
        signOut: Bool,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        if signOut { editConfig([Self.configKey: NSNull()]) }
        askSession("remove-device:\(deviceId)", resolve: resolve) { code, message, error in
            if signOut && code != Self.notConnected {
                DispatchQueue.main.async { self.pendingConfig[Self.configKey] = nil }
            }
            reject(code, message, error)
        }
    }

    /// A profile update's link and traffic options for the next start the
    /// system makes on its own; the running session already has them.
    @objc(updateStart:trafficOptions:resolver:rejecter:)
    func updateStart(
        configText: String,
        trafficOptions: String,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        editConfig([Self.configKey: configText, Self.trafficOptionsKey: trafficOptions])
        resolve(nil)
    }

    // --- internals ---

    /// Sends a device request to the running tunnel's extension and
    /// resolves its reply as text, or rejects with the reason it gives
    /// ({"error": ...}) or "Not connected" without a tunnel to ask.
    private func askSession(
        _ message: String,
        resolve: @escaping RCTPromiseResolveBlock,
        reject: @escaping RCTPromiseRejectBlock
    ) {
        Self.findManager(reject: reject) { manager in
            guard let session = manager?.connection as? NETunnelProviderSession, !Self.isDown(session.status) else {
                reject(Self.notConnected, "Not connected", nil)
                return
            }
            do {
                try session.sendProviderMessage(Data(message.utf8)) { reply in
                    guard let reply = reply else {
                        reject(Self.notConnected, "Not connected", nil)
                        return
                    }
                    if let failure = (try? JSONSerialization.jsonObject(with: reply)) as? [String: Any],
                       let reason = failure["error"] as? String {
                        reject("device", reason, nil)
                        return
                    }
                    resolve(String(decoding: reply, as: UTF8.self))
                }
            } catch {
                reject("provider_msg", error.localizedDescription, error)
            }
        }
    }

    /// Calls found with the saved Veil tunnel manager, or nil if there
    /// is none, without creating one: creating it asks for VPN
    /// permission, which the app asks for only on the first connect,
    /// not when it reads metrics at launch or exports the log.
    private static func findManager(
        reject: @escaping RCTPromiseRejectBlock,
        _ found: @escaping (NETunnelProviderManager?) -> Void
    ) {
        NETunnelProviderManager.loadAllFromPreferences { managers, err in
            if let err = err {
                reject("manager_load", err.localizedDescription, err)
                return
            }
            found(managers?.first(where: isVeilTunnel))
        }
    }

    private static func isVeilTunnel(_ manager: NETunnelProviderManager) -> Bool {
        (manager.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerBundleID
    }

    private func sendProviderMessage(
        _ data: Data,
        resolve: @escaping RCTPromiseResolveBlock,
        reject: @escaping RCTPromiseRejectBlock
    ) {
        Self.findManager(reject: reject) { manager in
            guard let manager = manager else {
                resolve(#"{"running":false}"#)
                return
            }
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
        guard let conn = note.object as? NETunnelProviderSession else { return }
        DispatchQueue.main.async { self.track(conn) }
    }

    /// Follows the tunnel's status: drains the extension's events while
    /// it is up or coming up, and sends STOPPED when it goes down without
    /// a stop from JS. Core's CONNECTED, not the system's status, says
    /// the tunnel is up.
    private func track(_ conn: NETunnelProviderSession) {
        let wasDown = Self.isDown(lastStatus)
        lastStatus = conn.status
        connection = conn
        guard Self.isDown(conn.status) else {
            startDrainingEvents()
            return
        }
        stopDrainingEvents()
        saveConfigEdits()
        let asked = stopRequested
        stopRequested = false
        if wasDown || asked { return }
        let removed = conn.status == .invalid
        Self.disconnectReason(of: conn) { reason in
            let message = reason.isEmpty && removed ? "The VPN configuration was removed" : reason
            DispatchQueue.main.async { self.emit(["type": Self.eventStopped, "message": message]) }
        }
    }

    /// Queues edits to the tunnel's providerConfiguration and saves them
    /// once the tunnel is down; at once if it is.
    private func editConfig(_ edits: [String: Any]) {
        DispatchQueue.main.async {
            self.pendingConfig.merge(edits) { $1 }
            self.pendingRevision += 1
            self.saveConfigEdits()
        }
    }

    /// Saves the waiting edits into the Veil tunnel's providerConfiguration
    /// while the tunnel is down and no other save runs. Main queue.
    private func saveConfigEdits() {
        guard !savingConfig, !pendingConfig.isEmpty,
              Self.isDown(connection?.status ?? .disconnected)
        else { return }
        savingConfig = true
        let edits = pendingConfig
        let revision = pendingRevision
        NETunnelProviderManager.loadAllFromPreferences { managers, loadErr in
            if let loadErr = loadErr {
                NSLog("Veil: loading the tunnel configuration failed: %@", loadErr.localizedDescription)
                self.finishConfigSave(succeeded: false, revision: revision)
                return
            }
            // Without a saved tunnel there is no configuration to edit or
            // redial with; the next start writes its own.
            guard let manager = managers?.first(where: Self.isVeilTunnel),
                  let proto = manager.protocolConfiguration as? NETunnelProviderProtocol
            else {
                self.finishConfigSave(succeeded: true, revision: revision)
                return
            }
            var providerCfg = proto.providerConfiguration ?? [:]
            for (key, value) in edits { providerCfg[key] = value is NSNull ? nil : value }
            proto.providerConfiguration = providerCfg
            manager.protocolConfiguration = proto
            manager.saveToPreferences { saveErr in
                if let saveErr = saveErr {
                    NSLog("Veil: saving the tunnel configuration failed: %@", saveErr.localizedDescription)
                }
                self.finishConfigSave(succeeded: saveErr == nil, revision: revision)
            }
        }
    }

    /// Ends a save of the edits queued at revision. A failed one keeps
    /// them for the next try; a done one clears them, unless more came
    /// meanwhile: then all go again, saved ones included.
    private func finishConfigSave(succeeded: Bool, revision: Int) {
        DispatchQueue.main.async {
            self.savingConfig = false
            guard succeeded else { return }
            if self.pendingRevision == revision { self.pendingConfig = [:] }
            self.saveConfigEdits()
        }
    }

    private func startDrainingEvents() {
        guard eventDrain == nil else { return }
        let timer = DispatchSource.makeTimerSource(queue: .main)
        timer.schedule(deadline: .now(), repeating: .seconds(1))
        timer.setEventHandler { [weak self] in self?.drainEvents() }
        timer.resume()
        eventDrain = timer
    }

    private func stopDrainingEvents() {
        eventDrain?.cancel()
        eventDrain = nil
    }

    /// Asks the extension for the core events it queued (a JSON array)
    /// and sends each as veil-event. While the extension cannot answer
    /// yet, the next tick asks again.
    private func drainEvents() {
        try? connection?.sendProviderMessage(Data("events".utf8)) { reply in
            guard let reply = reply,
                  let events = (try? JSONSerialization.jsonObject(with: reply)) as? [[String: Any]]
            else { return }
            DispatchQueue.main.async { events.forEach(self.emit) }
        }
    }

    private func emit(_ event: [String: Any]) {
        guard hasObservers else { return }
        sendEvent(withName: "veil-event", body: event)
    }

    private static func isDown(_ status: NEVPNStatus) -> Bool {
        status == .disconnected || status == .invalid
    }

    private static func containerFile(_ name: String) -> URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup)?.appendingPathComponent(name)
    }

    /// Why the tunnel last went down: the reason PacketTunnelProvider
    /// left when it ended the tunnel on its own, else the system's last
    /// disconnect error; "" if neither.
    private static func disconnectReason(of conn: NEVPNConnection, _ completion: @escaping (String) -> Void) {
        if let url = containerFile(stopReasonFileName),
           let reason = try? String(contentsOf: url, encoding: .utf8), !reason.isEmpty {
            completion(reason)
            return
        }
        conn.fetchLastDisconnectError { error in
            guard let error = error as NSError? else {
                completion("")
                return
            }
            completion("\(error.localizedDescription) (\(error.domain) \(error.code))")
        }
    }
}

/// This device as veil_set_device names it: a random ID kept in the
/// Keychain, so it outlives a reinstall, and a name for the user's
/// device list. The extension gets the JSON in providerConfiguration,
/// so starts the system makes (on demand, after a restart) announce
/// the device too. The ID never leaves the phone: core sends a hash.
enum DeviceIdentity {
    private static let service = "org.veil.device"
    private static let account = "id"
    // veil_set_device cuts a longer name; this one is cut whole characters first.
    private static let nameBytes = 64

    /// {"id","name"} JSON, or "" when the Keychain keeps no ID (no device is announced).
    static func json() -> String {
        guard let id = platformID(),
              let data = try? JSONSerialization.data(withJSONObject: ["id": id, "name": name()])
        else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    /// The stored ID, made and stored on first use. ThisDeviceOnly keeps
    /// it out of backups, so a phone restored from one is a new device.
    private static func platformID() -> String? {
        let item: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
        var lookup = item
        lookup[kSecReturnData as String] = true
        var found: CFTypeRef?
        if SecItemCopyMatching(lookup as CFDictionary, &found) == errSecSuccess,
           let data = found as? Data,
           let id = String(data: data, encoding: .utf8), !id.isEmpty {
            return id
        }
        let id = UUID().uuidString
        var added = item
        added[kSecValueData as String] = Data(id.utf8)
        added[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(added as CFDictionary, nil) == errSecSuccess ? id : nil
    }

    /// "<model> · iOS <version> · Veil <version>", the model as the
    /// hardware names it (e.g. iPhone15,2).
    private static func name() -> String {
        var info = utsname()
        uname(&info)
        let model = withUnsafeBytes(of: &info.machine) { raw in
            String(decoding: raw.prefix { $0 != 0 }, as: UTF8.self)
        }
        let os = ProcessInfo.processInfo.operatingSystemVersion
        let app = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? ""
        var name = "\(model) · iOS \(os.majorVersion).\(os.minorVersion) · Veil \(app)"
        while name.utf8.count > nameBytes { name.removeLast() }
        return name
    }
}
