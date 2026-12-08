// Profile + settings persistence backed by AsyncStorage.
//
// Mirrors the schema the desktop client persists through
// tauri-plugin-store so a future profile-export feature can move
// blobs between desktop and mobile without reshape.

import AsyncStorage from "@react-native-async-storage/async-storage";

import { SETTINGS_VERSION, migrateSettings } from "./traffic";

const KEY_PROFILES = "veil:profiles";
const KEY_ACTIVE = "veil:active_profile";
const KEY_SETTINGS = "veil:settings";
const KEY_SESSION_PROFILE = "veil:session_profile";

// A profile is { id, name, config } (config: its veil:// link), plus
// the server group ("" Auto) and pinned node ID ("" none) the user
// chose for it, absent until chosen.
export async function loadProfiles() {
  const raw = await AsyncStorage.getItem(KEY_PROFILES);
  return raw ? JSON.parse(raw) : [];
}

export async function saveProfiles(profiles) {
  await AsyncStorage.setItem(KEY_PROFILES, JSON.stringify(profiles));
}

export async function loadActiveId() {
  return AsyncStorage.getItem(KEY_ACTIVE);
}

export async function saveActiveId(id) {
  if (id == null) await AsyncStorage.removeItem(KEY_ACTIVE);
  else await AsyncStorage.setItem(KEY_ACTIVE, id);
}

// The profile the last connect used: the panel's updates during that
// session go to it, also once the app restarts under a running tunnel.
export async function loadSessionProfileId() {
  return AsyncStorage.getItem(KEY_SESSION_PROFILE);
}

export async function saveSessionProfileId(id) {
  await AsyncStorage.setItem(KEY_SESSION_PROFILE, id);
}

export const DEFAULT_SETTINGS = {
  version: SETTINGS_VERSION,
  // Traffic shaping and cover traffic (see ./traffic.js), both off.
  mimicry: "",
  decoy: false,
  // The transport to use on servers that offer several, "" to race
  // them all (see chosenTransport in ./shareLink.js).
  transport: "",
  // Russian sites dial from the user's own address (preset:ru), so
  // the exit's IP never reaches them.
  ruDirect: true,
  // excludedApps (Android): package names that bypass the VPN. Absent
  // until the first-run prefill writes it, so it has no default here.
  // seenPresetApps: the built-in Russian apps already offered (ticked
  // once), so one the user unticks is never ticked again. Absent on an
  // install that predates it; see syncExcludedApps.
};

// Stored settings, migrated, over the defaults, so a setting added
// after the user last saved starts at its default. A migration is
// saved at once, so it runs once.
export async function loadSettings() {
  const raw = await AsyncStorage.getItem(KEY_SETTINGS);
  if (!raw) return DEFAULT_SETTINGS;
  const stored = JSON.parse(raw);
  const migrated = migrateSettings(stored);
  if (migrated !== stored) await saveSettings(migrated);
  return { ...DEFAULT_SETTINGS, ...migrated };
}

export async function saveSettings(settings) {
  await AsyncStorage.setItem(KEY_SETTINGS, JSON.stringify(settings));
}
