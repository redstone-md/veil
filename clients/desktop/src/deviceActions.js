// The app's actions on the user's devices: listing them and removing
// one to free its slot. Removing this device is a sign-out, which ends
// the session, so main.js does it (signOut). The pure rules live in
// ./devices.js.

import { invoke } from "@tauri-apps/api/core";
import { state, set } from "./store.js";
import { openModal, toast } from "./dialogs.js";

export class DeviceActions {
  // Counts device-list loads; only the latest one's answer is kept.
  #loads = 0;
  #pushLog;
  #signOut;

  /** pushLog adds a line to the Log tab; signOut(id) removes this device. */
  constructor({ pushLog, signOut }) {
    this.#pushLog = pushLog;
    this.#signOut = signOut;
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
        onSubmit: () => this.#signOut(device.id),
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

  /** Reloads a list the user may be looking at: a device admitted after a removal changes it. */
  reloadShown() {
    if (state.devices.list || state.subpage === "devices") this.loadDevices();
  }
}
