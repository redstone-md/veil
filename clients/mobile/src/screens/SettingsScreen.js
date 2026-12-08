// Settings: what the next connect does, the user's devices, the
// traffic options core applies, the active server's pinned node, and
// the log export.

import { Linking, Platform, ScrollView, StyleSheet } from "react-native";
import { nativeApplicationVersion } from "expo-application";

import { activeProfile, patchSettings, pinNode, useMetrics, useStore } from "../appStore";
import { chosenTransport, groupsOf, nodeChoice, nodesOf, transportsOf } from "../shareLink";
import { isLive, transportLabel } from "../tunnelStatus";
import { Row, Subheader, SwitchRow } from "../ui/list";
import { MenuRow } from "../ui/MenuRow";
import { SegmentedButtons } from "../ui/SegmentedButtons";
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
  const openScreen = useStore((s) => s.openScreen);

  return (
    <SubScreen title="Settings">
      <ScrollView>
        <Subheader>Connection</Subheader>
        {isAndroid && (
          <Row leading="autoConnect" title="Connect automatically" description="Uses Android's Always-on VPN"
               trailing="external" onPress={openVpnSettings} />
        )}
        <RuDirectRow />
        <TransportRow />
        {isAndroid && <ExcludedAppsRow />}
        <Row leading="devices" title="Devices" trailing="open" onPress={() => openScreen("devices")} />

        <Subheader>Traffic</Subheader>
        <SwitchRow leading="decoy" title="Cover traffic" description="Sends decoy requests while idle. Uses data and battery."
                   value={decoy} onValueChange={(v) => patchSettings({ decoy: v })} />
        <Row leading="shaping" title="Traffic shaping"
             description="Hides the VPN's traffic pattern from blockers. Slightly slower." />
        <SegmentedButtons
          style={styles.segments}
          options={SHAPING}
          value={mimicry}
          onValueChange={(v) => patchSettings({ mimicry: v })}
        />

        <PinnedNodeRow />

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

// The active server's transports to choose from, when it has more than
// one: Auto races them all, a choice keeps only that one.
function TransportRow() {
  const config = useStore((s) => s.editor);
  const choice = useStore((s) => s.settings.transport);
  const profile = useStore(activeProfile) ?? {};
  const transports = transportsOf(config, profile);
  if (transports.length < 2) return null;
  const options = [{ value: "", label: "Auto" }, ...transports.map((t) => ({ value: t, label: transportLabel(t) }))];
  return (
    <>
      <Row leading="transport" title="Transport" description="Auto tries each and keeps the one that answers" />
      <SegmentedButtons
        style={styles.segments}
        options={options}
        value={chosenTransport(choice, config, profile)}
        onValueChange={(v) => patchSettings({ transport: v })}
      />
    </>
  );
}

// The active server's nodes to pin one, when it has more than one: None
// lets core pick by latency and load within the group. Fixed while live,
// like the group on the connect screen.
function PinnedNodeRow() {
  const profile = useStore(activeProfile);
  const live = useStore((s) => isLive(s.tunnel));
  const nodes = nodesOf(profile?.config).filter((n) => n.id);
  if (nodes.length < 2) return null;
  const named = groupsOf(profile.config).length > 1;
  const options = [
    { value: "", label: "None" },
    ...nodes.map((n) => ({ value: n.id, label: named ? `${n.name || n.id} · ${n.group}` : n.name || n.id })),
  ];
  return (
    <>
      <Subheader>Advanced</Subheader>
      <MenuRow leading="pin" title="Pinned server" options={options} value={nodeChoice(profile, profile.config).node}
               onValueChange={pinNode} disabled={live} />
    </>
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
});
