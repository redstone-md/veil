// Adds a server from a veil:// link, whichever way it reached the app:
// a link opened from another app, the clipboard, or a scanned QR code.
// Each asks the user before a profile is saved.

import { useEffect } from "react";
import { Alert, Linking } from "react-native";
import * as Clipboard from "expo-clipboard";

import { bootPersistedState, commitProfile, selectProfileId, useStore } from "./appStore";
import { parseShareLink } from "./shareLink";

/**
 * Checks the link in text and asks whether to add its server, listing
 * every address the link dials. fromOtherApp says so in the prompt,
 * since the user did not bring that link in from inside Veil. A link
 * that is already a profile becomes the active one instead.
 */
export function offerImport(text, { fromOtherApp = false } = {}) {
  const parsed = parseShareLink(text);
  if (parsed.error) {
    Alert.alert("Cannot add this server", parsed.error);
    return;
  }
  const { profiles } = useStore.getState();
  const existing = profiles.find((p) => p.config === parsed.link);
  if (existing) {
    selectProfileId(existing.id);
    Alert.alert("Already added", `${existing.name} is now selected.`);
    return;
  }
  const origin = fromOtherApp ? "Another app opened this link.\n\n" : "";
  Alert.alert("Add server?", origin + parsed.addresses.join("\n"), [
    { text: "Cancel", style: "cancel" },
    {
      text: "Add",
      onPress: () =>
        commitProfile({
          id: String(Date.now()),
          name: `Server ${useStore.getState().profiles.length + 1}`,
          config: parsed.link,
        }),
    },
  ]);
}

export async function pasteFromClipboard() {
  offerImport(await Clipboard.getStringAsync());
}

// The app's other URL schemes (org.veil.mobile, used by dev builds) carry no link.
const offerOpenedUrl = (url) => {
  if (url?.startsWith("veil://")) offerImport(url, { fromOtherApp: true });
};

/**
 * Offers the veil:// link that launched the app, once the stored
 * profiles are loaded (to find it among them and add after them), and
 * each link opened while the app runs.
 */
export function useLinkImport() {
  useEffect(() => {
    bootPersistedState()
      .then(() => Linking.getInitialURL())
      .then(offerOpenedUrl)
      .catch((e) => console.warn("Veil: offering the link that opened the app failed:", e));
    const sub = Linking.addEventListener("url", ({ url }) => offerOpenedUrl(url));
    return () => sub.remove();
  }, []);
}
