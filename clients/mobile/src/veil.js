// Native bridge to the platform-specific Veil tunnel implementation.
//
// On iOS the tunnel runs in a NetworkExtension PacketTunnelProvider
// process; on Android in a long-lived VpnService. Both load libveil
// out-of-process. The JS side talks to them through a thin
// NativeModules bridge defined in:
//
//   ios/PacketTunnelProvider/VeilBridge.swift
//   android/app/src/main/java/org/veil/mobile/VeilBridge.kt
//
// The shape exposed here intentionally mirrors @veil/node so the
// React Native UI and any future Node-side tooling can share JS
// helpers without forking on platform.

import { NativeEventEmitter, NativeModules, Platform, Share } from "react-native";

import { composeLogExport } from "./logExport";
import { chosenTransport, nodeChoice } from "./shareLink";

const { VeilBridge } = NativeModules;

if (!VeilBridge) {
  console.warn(
    "Veil: native bridge not linked. Mobile builds need the iOS NetworkExtension target or the Android VpnService module installed."
  );
}

const emitter = VeilBridge ? new NativeEventEmitter(VeilBridge) : null;

export { EVENT_TYPES } from "./tunnelStatus";

/** The text of a bridge rejection, for the user. */
export const errorText = (e) => (e instanceof Error ? e.message : String(e));

/**
 * Start a Veil session with the supplied veil:// link, JSON or YAML
 * config text, the user's settings and the profile's choices
 * ({ group, pinnedNode }). With ruDirect (on unless false), the core
 * sends Russian sites (preset:ru, by domain and network) around the
 * tunnel. mimicry and decoy, as settings store them, reach core as
 * traffic options (veil_set_traffic_options), over the profile's own;
 * so do the transport, group and pinned node while this profile has
 * them. On Android, the apps named in excludedApps (package names)
 * bypass the VPN entirely; iOS ignores the list. The native side names
 * this device to core itself (veil_set_device), so the platform's ID
 * never passes through JS.
 * Returns a Promise that resolves once the native side has accepted the
 * request; runtime state surfaces through onEvent().
 */
export async function start(
  configText,
  { ruDirect = true, excludedApps = [], mimicry = "", decoy = false, transport = "" } = {},
  choices = {},
) {
  if (!VeilBridge) throw new Error("Veil native bridge not available");
  const trafficOptions = {
    mimicry, decoy,
    transport: chosenTransport(transport, configText, choices),
    ...nodeChoice(choices, configText),
  };
  return VeilBridge.start(configText, { ruDirect, excludedApps, trafficOptions: JSON.stringify(trafficOptions) });
}

/**
 * The user's devices as the session's node lists them: [{ id, name,
 * last_seen, current }]. Rejects with the reason when there is no
 * session or the node does not answer (within 15 s).
 */
export async function devices() {
  if (!VeilBridge) throw new Error("Veil native bridge not available");
  return JSON.parse(await VeilBridge.devices());
}

/**
 * Frees device id's slot. Removing this device signs it out: core ends
 * the session (STOPPED). Removing another from a session held at the
 * device limit reconnects it.
 */
export async function removeDevice(id) {
  if (!VeilBridge) throw new Error("Veil native bridge not available");
  return VeilBridge.removeDevice(id);
}

/**
 * Android: the launchable apps installed on the device, other than
 * Veil itself, as [{ packageName, label }]. Empty on iOS, which cannot
 * exclude apps from a VPN.
 */
export async function installedApps() {
  if (Platform.OS !== "android" || !VeilBridge) return [];
  return VeilBridge.installedApps();
}

export async function stop() {
  if (!VeilBridge) throw new Error("Veil native bridge not available");
  return VeilBridge.stop();
}

export async function metricsJson() {
  if (!VeilBridge) return JSON.stringify({ running: false });
  return VeilBridge.metricsJson();
}

export async function libraryVersion() {
  if (!VeilBridge) return JSON.stringify({ version: "unavailable" });
  return VeilBridge.libraryVersion();
}

/**
 * Opens the system share sheet with the tunnel's session log (current
 * and rotated-out file) and the last reason the tunnel went down, as
 * one text file. Resolves once the sheet closes (iOS) or opens
 * (Android), or with "Not available yet" where the native side cannot
 * read the log.
 */
export async function exportLog() {
  if (!VeilBridge?.readLog) return "Not available yet";
  const [{ previous, current }, disconnectError] = await Promise.all([
    VeilBridge.readLog(),
    VeilBridge.lastDisconnectError(),
  ]);
  const text = composeLogExport({ previous, current, disconnectError, exportedAt: new Date() });
  // React Native's Share drops `url` on Android, so the bridge shares
  // the file there itself.
  if (Platform.OS === "android") return VeilBridge.shareLogExport(text);
  await Share.share({ url: await VeilBridge.saveLogExport(text) });
}

/**
 * Subscribe to runtime events. Returns an unsubscribe function.
 */
export function onEvent(handler) {
  if (!emitter) return () => {};
  const sub = emitter.addListener("veil-event", handler);
  return () => sub.remove();
}

export const PLATFORM_TUNNEL_KIND =
  Platform.OS === "ios" ? "NetworkExtension" : "VpnService";
