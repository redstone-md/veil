// Settings: what the next connect does, the traffic options core
// applies, and the log export.

import { Linking, Platform, ScrollView, StyleSheet } from "react-native";
import { SegmentedButtons } from "react-native-paper";
import { nativeApplicationVersion } from "expo-application";

import { patchSettings, useMetrics, useStore } from "../appStore";
import { Row, Subheader, SwitchRow } from "../ui/list";
import { useLogExport } from "../ui/useLogExport";
import { SubScreen } from "../ui/SubScreen";

const SOURCE_URL = "https://github.com/redstone-md/veil";

// settings.mimicry values, "" for off.
const SHAPING = [
  { value: "", label: "Off" },
  { value: "browse", label: "Browsing" },
  { value: "video", label: "Video" },
  { value: "msg", label: "Messaging" },
];

// Always-on VPN lives in Android's VPN settings; an OEM build without
// that screen gets the app's own settings page.
const openVpnSettings = () =>
  Linking.sendIntent("android.settings.VPN_SETTINGS").catch(() => Linking.openSettings());

export function SettingsScreen() {
  const decoy = useStore((s) => !!s.settings.decoy);
  const mimicry = useStore((s) => s.settings.mimicry || "");
  const isAndroid = Platform.OS === "android";

  return (
    <SubScreen title="Settings">
      <ScrollView>
        <Subheader>Connection</Subheader>
        {isAndroid && (
          <Row leading="autoConnect" title="Connect automatically" description="Uses Android's Always-on VPN"
               trailing="external" onPress={openVpnSettings} />
        )}
        <RuDirectRow />
        {isAndroid && <ExcludedAppsRow />}

        <Subheader>Traffic</Subheader>
        <SwitchRow leading="decoy" title="Cover traffic" description="Sends decoy requests while idle. Uses data and battery."
                   value={decoy} onValueChange={(v) => patchSettings({ decoy: v })} />
        <Row leading="shaping" title="Traffic shaping"
             description="Hides the VPN's traffic pattern from blockers. Slightly slower." />
        <SegmentedButtons
          style={styles.segments}
          value={mimicry}
          onValueChange={(v) => patchSettings({ mimicry: v })}
          buttons={SHAPING.map((s) => ({ ...s, showSelectedCheck: true, labelStyle: styles.segmentLabel }))}
        />

        <Subheader>About</Subheader>
        <ExportLogRow />
        <Row leading="source" title="Source on GitHub" trailing="external" onPress={() => Linking.openURL(SOURCE_URL)} />
        <Row leading="version" title="Version" description={nativeApplicationVersion ?? "Unknown"} />
      </ScrollView>
    </SubScreen>
  );
}

// The connected server denies Russian sites, so the core sends them
// direct whatever settings.ruDirect says.
const isDirectRequired = (m) => !!(m.connected && m.direct_required);

// Read at connect. While connected to a server that requires it, the
// row shows on and locked.
function RuDirectRow() {
  const ruDirect = useStore((s) => !!s.settings.ruDirect);
  const directRequired = useMetrics(isDirectRequired) ?? false;
  return (
    <SwitchRow
      leading="ruDirect" title="Russian sites bypass the VPN"
      description={directRequired ? "Required by this server" : "Takes effect on next connect"}
      value={ruDirect || directRequired} disabled={directRequired}
      onValueChange={(v) => patchSettings({ ruDirect: v })}
    />
  );
}

function ExcludedAppsRow() {
  const count = useStore((s) => s.settings.excludedApps?.length ?? 0);
  const openScreen = useStore((s) => s.openScreen);
  return (
    <Row leading="apps" title="Apps that bypass the VPN" description={count ? `${count} selected` : "None"}
         trailing="open" onPress={() => openScreen("apps")} />
  );
}

function ExportLogRow() {
  const [note, exportLog] = useLogExport();
  return <Row leading="log" title="Export log" description={note} onPress={exportLog} />;
}

const styles = StyleSheet.create({
  segments: { marginHorizontal: 16, marginTop: 4, marginBottom: 8 },
  segmentLabel: { fontSize: 14 },
});
