// Adds a server from a veil:// link, whichever way it reached the app:
// a link opened from another app, the clipboard, or a scanned QR code.
// Each asks the user before a profile is saved.

import { useEffect } from "react";
import { Alert, Linking } from "react-native";
import * as Clipboard from "expo-clipboard";

import { commitProfile, selectProfileId, useStore } from "./appStore";
import { parseShareLink } from "./shareLink";

/**
 * Checks the link in text and asks whether to add its server. A link
 * that is already a profile becomes the active one instead.
 */
export function offerImport(text) {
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
  Alert.alert("Add server?", parsed.address, [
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
  if (url?.startsWith("veil://")) offerImport(url);
};

/**
 * Offers the veil:// link that launched the app, and each one opened
 * while it runs. Profiles finish loading from storage long before the
 * user answers the prompt, so the new one lands after them.
 */
export function useLinkImport() {
  useEffect(() => {
    Linking.getInitialURL().then(offerOpenedUrl);
    const sub = Linking.addEventListener("url", ({ url }) => offerOpenedUrl(url));
    return () => sub.remove();
  }, []);
}
