// The app's actions on the user's devices and core's session events
// about them: listing and removing devices, signing this computer out,
// the panel's profile updates, the no-servers wait, and TUN capture at
// the device limit. main.js builds one and hands it core's events; the
// pure rules live in ./devices.js.

import { invoke } from "@tauri-apps/api/core";
import { state, set } from "./store.js";
import { openModal, toast } from "./dialogs.js";
import { nodesOf, serverHosts } from "./profiles.js";
import { DEVICE_LIMIT, NO_NODES, PROFILE_UPDATE, captureLifted, sessionEventPatch } from "./devices.js";

export class DeviceActions {
  // Set while this device removes itself: core then ends the session,
  // which is a sign-out, not a failure.
  #signingOut = false;
  // Counts device-list loads; only the latest one's answer is kept.
  #loads = 0;
  // TUN capture changes, applied one after another.
  #captureQueue = Promise.resolve();
  #pushLog;
  #persistProfiles;
  #currentSession;

  /**
   * pushLog adds a line to the Log tab, persistProfiles saves the
   * profiles, and currentSession returns main.js's running session
   * ({ mode, started, profileId, group, lifted }) or null.
   */
  constructor({ pushLog, persistProfiles, currentSession }) {
    this.#pushLog = pushLog;
    this.#persistProfiles = persistProfiles;
    this.#currentSession = currentSession;
  }

  // The views' actions, bound so they can be passed around.

  // Only a session that is up can ask its node for the user's devices.
  canListDevices = () => state.status === "connected" || state.status === "device_limit";

  loadDevices = async () => {
    if (!this.canListDevices()) return;
    const load = ++this.#loads;
    set((s) => ({ devices: { ...s.devices, loading: true, error: "" } }));
    try {
      const list = await invoke("veil_devices");
      if (load === this.#loads) set((s) => ({ devices: { ...s.devices, list, loading: false, error: "" } }));
    } catch (e) {
      if (load === this.#loads) set((s) => ({ devices: { ...s.devices, loading: false, error: String(e) } }));
    }
  };

  // Frees another device's slot; this device asks first, since removing
  // it signs it out.
  removeDevice = async (device) => {
    if (device.current) {
      openModal({
        title: "Sign out this device?",
        body: "Veil disconnects and frees this computer's slot. Connecting again takes a slot.",
        submitLabel: "Sign out",
        danger: true,
        onSubmit: () => this.#signOut(device),
      });
      return;
    }
    if (state.devices.removing) return;
    set((s) => ({ devices: { ...s.devices, removing: device.id } }));
    try {
      await invoke("veil_remove_device", { id: device.id });
    } catch (e) {
      set((s) => ({ devices: { ...s.devices, removing: "" } }));
      toast("Couldn't remove the device: " + e);
      return;
    }
    this.#pushLog("device removed");
    set((s) => ({ devices: { ...s.devices, removing: "", list: s.devices.list?.filter((d) => d.id !== device.id) ?? null } }));
    // A session at the limit reconnects by itself; Connected reloads the list.
    if (state.status === "connected") this.loadDevices();
  };

  // Whether the session is ending because this device signed out.
  get signingOut() { return this.#signingOut; }

  // A session starts or ends: no sign-out pending.
  reset() { this.#signingOut = false; }

  /**
   * Takes core events 7, 8 and 9 for the session and returns true;
   * false for any other. Their messages are not for the column: 8's is
   * the link with the user's key, 9's a flag. A late event from a
   * session already stopped changes nothing.
   */
  takeEvent(e, session) {
    if (![DEVICE_LIMIT, PROFILE_UPDATE, NO_NODES].includes(e.type)) return false;
    if (!session) return true;
    if (e.type === PROFILE_UPDATE) {
      this.#takeProfileUpdate(e, session);
      return true;
    }
    set(sessionEventPatch(state, e, { profileId: session.profileId, group: session.group, now: Date.now() }));
    if (e.type === NO_NODES) {
      this.#pushLog(e.message === "0" ? "servers are back" : "no servers to connect to");
      return true;
    }
    this.#pushLog("device limit reached");
    this.#trackCapture(e, session);
    this.loadDevices();
    return true;
  }

  // After core event 1: restores capture once the device is admitted,
  // and reloads a list the user may be looking at.
  connected(e, session) {
    this.#trackCapture(e, session);
    if (state.devices.list || state.subpage === "devices") this.loadDevices();
  }

  async #signOut(device) {
    this.#signingOut = true;
    try {
      await invoke("veil_remove_device", { id: device.id });
    } catch (e) {
      this.#signingOut = false;
      throw new Error("Couldn't sign out: " + e);
    }
    this.#pushLog("signed out this device");
  }

  // Lifts or restores a TUN session's capture as core event e calls for
  // (captureLifted). The limit can arrive before tun_start returns, so
  // each change waits for the start call, and skips a session since stopped.
  #trackCapture(e, session) {
    if (session?.mode !== "tun") return;
    const lifted = captureLifted(session.lifted, e);
    if (lifted === session.lifted) return;
    session.lifted = lifted;
    this.#captureQueue = this.#captureQueue
      .then(() => session.started.catch(() => {}))
      .then(async () => {
        if (this.#currentSession() !== session) return;
        await invoke("tun_set_capture", { capture: !lifted });
        this.#pushLog(lifted ? "traffic goes direct until a device slot frees" : "traffic goes through the VPN");
      })
      .catch((err) => this.#pushLog("capture: " + err));
  }

  // The panel's new link for the session's profile. It carries the user's
  // key, so it goes into the stored profile and nowhere else: no log, no
  // liveStats. TUN mode routes the new nodes' hosts around the tunnel.
  async #takeProfileUpdate(e, session) {
    const patch = sessionEventPatch(state, e, { profileId: session.profileId, now: Date.now() });
    if (!patch) return;
    set(patch);
    this.#pushLog(`servers updated (${nodesOf(e.message).length})`);
    await this.#persistProfiles().catch((err) => this.#pushLog("profiles persist failed: " + err));
    if (session.mode === "tun") {
      await invoke("tun_add_bypass", { hosts: serverHosts(e.message) }).catch((err) => this.#pushLog("bypass routes: " + err));
    }
  }
}
