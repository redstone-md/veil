// Veil iOS — Swift wrapper over the libveil C ABI.
//
// Mirrors the safety story of sdks/veil-rs but in Swift: an opaque
// handle, RAII Stop on deinit, structured Event delivery via a
// Swift closure, errors thrown rather than returned as raw codes.
//
// libveil's event callback fires from an internal goroutine; we hop
// onto a serial DispatchQueue before invoking the user's closure so
// the Swift side never sees re-entrancy.
//
// Packets never pass through Swift: libveil reads and writes the
// tunnel's utun socket itself (veil_mobile_start_with_tun), as
// WireGuard for iOS does.

import Foundation
import NetworkExtension

final class VeilSession {

    /// Receives the VeilEventType and its JSON payload.
    typealias EventHandler = (Int32, String) -> Void

    private var handle: VeilHandle = 0
    private let queue = DispatchQueue(label: "org.veil.event-queue")
    private var onEvent: EventHandler?
    // Retained box for the C user_data so the trampoline can find its
    // way back to this Swift instance without us having to keep a
    // global registry.
    private var userDataBox: VeilUserData?

    /// The user's own direct-routing rules, in the veil_add_direct_rules
    /// payload shape. libveil routes the TUN flows they match by IP,
    /// TLS SNI or HTTP Host and dials them from this process, whose
    /// sockets iOS keeps out of the tunnel.
    struct DirectRules: Encodable {
        let directDomains: [String]
        let directCIDRs: [String]

        /// Russian domains and networks: the "Russian sites around the
        /// VPN" toggle.
        static let russia = DirectRules(directDomains: ["preset:ru"], directCIDRs: ["preset:ru"])

        enum CodingKeys: String, CodingKey {
            case directDomains = "direct_domains"
            case directCIDRs = "direct_cidrs"
        }
    }

    /// Starts a session carrying the traffic of the tunnel's utun
    /// socket tunFD, which stays the system's: libveil works on a
    /// duplicate. device is the veil_set_device JSON the app saved
    /// (VeilBridge.swift DeviceIdentity); "" announces no device.
    static func start(
        configText: String,
        directRules: DirectRules?,
        trafficOptions: String,
        device: String,
        tunFD: Int32,
        onEvent: @escaping EventHandler
    ) throws -> VeilSession {
        let s = VeilSession()
        s.onEvent = onEvent

        let h: VeilHandle = configText.withCString { cstr in
            return veil_create(cstr)
        }
        guard h != 0 else { throw VeilError.createFailed(lastError()) }
        s.handle = h

        if let directRules = directRules {
            let json = String(decoding: try JSONEncoder().encode(directRules), as: UTF8.self)
            let rc = json.withCString { veil_add_direct_rules(h, $0) }
            if rc != 0 {
                let reason = lastError()
                veil_destroy(h)
                s.handle = 0
                throw VeilError.directRulesRejected(rc, reason)
            }
        }

        // The user's traffic shaping and cover traffic, as
        // veil_set_traffic_options JSON; over the profile's own.
        let trafficRC = trafficOptions.withCString { veil_set_traffic_options(h, $0) }
        if trafficRC != 0 {
            let reason = lastError()
            veil_destroy(h)
            s.handle = 0
            throw VeilError.trafficOptionsRejected(trafficRC, reason)
        }

        if !device.isEmpty {
            let deviceRC = device.withCString { veil_set_device(h, $0) }
            if deviceRC != 0 {
                let reason = lastError()
                veil_destroy(h)
                s.handle = 0
                throw VeilError.deviceRejected(deviceRC, reason)
            }
        }

        let box = VeilUserData(owner: s)
        s.userDataBox = box
        let userPtr = Unmanaged.passUnretained(box).toOpaque()

        let rc = veil_mobile_start_with_tun(h, tunFD, veil_event_trampoline, userPtr)
        if rc != 0 {
            let reason = lastError()
            veil_destroy(h)
            s.handle = 0
            throw VeilError.startFailed(rc, reason)
        }
        return s
    }

    static func libraryVersion() -> String {
        takeString(veil_version_string()) ?? #"{"version":"unavailable","commit":"","date":""}"#
    }

    /// Also append libveil's session log to the file at path (an App
    /// Group container file, so the app can export it); earlier runs stay.
    static func setLogPath(_ path: String) -> Bool {
        path.withCString { veil_set_log_path($0) } == 0
    }

    /// Adds a line of the extension's own (a lifecycle step, a stop
    /// reason, memory use) to libveil's session log.
    static func log(_ message: String) {
        message.withCString { veil_log_message($0) }
    }

    /// libveil's in-memory session log of this process, oldest line first.
    static func logSnapshot() -> String {
        takeString(veil_log_snapshot()) ?? ""
    }

    /// Why the last failing libveil call failed; empty if none.
    static func lastError() -> String {
        takeString(veil_last_error()) ?? ""
    }

    /// Copies a string libveil returned and frees libveil's copy.
    private static func takeString(_ raw: UnsafeMutablePointer<CChar>?) -> String? {
        guard let raw = raw else { return nil }
        defer { veil_free_string(raw) }
        return String(cString: raw)
    }

    func metricsJson() -> String {
        guard handle != 0 else { return #"{"running":false}"# }
        return VeilSession.takeString(veil_get_metrics(handle)) ?? #"{"running":false}"#
    }

    /// The user's devices as the session's node lists them
    /// (veil_list_devices JSON). Waits up to 15 s for the node, so keep
    /// it off queues that must stay responsive.
    func listDevices() throws -> String {
        guard let list = VeilSession.takeString(veil_list_devices(handle)) else {
            throw VeilError.deviceRequestFailed(VeilSession.lastError())
        }
        return list
    }

    /// Frees device id's slot (veil_remove_device); waits like listDevices.
    func removeDevice(_ id: String) throws {
        let rc = id.withCString { veil_remove_device(handle, $0) }
        if rc != 0 { throw VeilError.deviceRequestFailed(VeilSession.lastError()) }
    }

    func stop() {
        if handle != 0 {
            _ = veil_stop(handle)
            veil_destroy(handle)
            handle = 0
        }
    }

    deinit { stop() }

    // The C event callback hops back into Swift through this method.
    fileprivate func deliverEvent(kind: Int32, jsonCString: UnsafePointer<CChar>?) {
        guard let jsonCString = jsonCString else { return }
        let json = String(cString: jsonCString)
        let handler = onEvent
        queue.async { handler?(kind, json) }
    }
}

private final class VeilUserData {
    weak var owner: VeilSession?
    init(owner: VeilSession) { self.owner = owner }
}

@_cdecl("veil_event_trampoline")
private func veil_event_trampoline(
    _ kind: Int32,
    _ json: UnsafePointer<CChar>?,
    _ user: UnsafeMutableRawPointer?
) {
    guard let user = user else { return }
    let box = Unmanaged<VeilUserData>.fromOpaque(user).takeUnretainedValue()
    box.owner?.deliverEvent(kind: kind, jsonCString: json)
}

enum VeilError: LocalizedError {
    case missingConfig
    case noTunnelSocket
    case createFailed(String)
    case directRulesRejected(Int32, String)
    case trafficOptionsRejected(Int32, String)
    case deviceRejected(Int32, String)
    case deviceRequestFailed(String)
    case startFailed(Int32, String)

    var errorDescription: String? {
        switch self {
        case .missingConfig:        return "missing veil_config in providerConfiguration"
        case .noTunnelSocket:       return "the packet tunnel's utun socket was not found"
        case .createFailed(let reason): return reason.isEmpty ? "configuration rejected" : reason
        case .directRulesRejected(let rc, let reason): return "direct rules rejected (\(rc)): \(reason)"
        case .trafficOptionsRejected(let rc, let reason): return "traffic options rejected (\(rc)): \(reason)"
        case .deviceRejected(let rc, let reason): return "device rejected (\(rc)): \(reason)"
        case .deviceRequestFailed(let reason): return reason.isEmpty ? "the server did not answer" : reason
        case .startFailed(let rc, let reason):  return "start failed (\(rc)): \(reason)"
        }
    }
}
