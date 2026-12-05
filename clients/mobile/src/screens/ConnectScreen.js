// The connect screen: the tunnel's state set large, the session's
// numbers and the server near the bottom, one button under them. While
// the tunnel is up the whole screen turns green.

import { ScrollView, StyleSheet, View, useColorScheme } from "react-native";
import { Appbar, Button, Divider, ProgressBar, Text, ThemeProvider, useTheme } from "react-native-paper";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import * as veil from "../veil";
import { useMetrics, useStore } from "../appStore";
import { formatElapsed, formatLatency, formatRate } from "../format";
import { serverAddress } from "../shareLink";
import { connectView } from "../tunnelStatus";
import { ICONS } from "../ui/icons";
import { Row } from "../ui/list";
import { useLogExport } from "../ui/useLogExport";
import { appTheme, connectedTheme } from "../ui/theme";

const activeProfile = (s) => s.profiles.find((p) => p.id === s.activeId);

export function ConnectScreen() {
  const scheme = useColorScheme();
  const connected = useStore((s) => s.tunnel.phase === "connected");
  return (
    <ThemeProvider theme={connected ? connectedTheme(scheme) : appTheme(scheme)}>
      <ConnectField />
    </ThemeProvider>
  );
}

function ConnectField() {
  const { colors } = useTheme();
  const { bottom } = useSafeAreaInsets();
  const tunnel = useStore((s) => s.tunnel);
  const profile = useStore(activeProfile);
  const openScreen = useStore((s) => s.openScreen);
  const view = connectView(tunnel, { hasServer: !!profile });
  const { phase } = tunnel;

  return (
    <View style={[styles.screen, { backgroundColor: colors.surface, paddingBottom: bottom }]}>
      <Appbar.Header>
        <Appbar.Content title="Veil" />
        <Appbar.Action icon={ICONS.settings} accessibilityLabel="Settings" onPress={() => openScreen("settings")} />
      </Appbar.Header>

      <ScrollView style={styles.state} contentContainerStyle={styles.stateContent}>
        {/* Display type at 57 is past any scaled body size; larger would break "Connecting" mid-word. */}
        <Text style={[styles.headline, { color: colors.onSurface }]} maxFontSizeMultiplier={1} accessibilityRole="header">
          {view.title}
        </Text>
        {phase === "connected" && <Elapsed />}
        {view.detail ? <Text style={[styles.detail, { color: colors.onSurfaceVariant }]}>{view.detail}</Text> : null}
        {phase === "connecting" && (
          <ProgressBar indeterminate color={colors.primary} style={[styles.progress, { backgroundColor: colors.secondaryContainer }]} />
        )}
        {phase === "error" && <ExportLogLink />}
      </ScrollView>

      {phase === "connected" && <SessionStats />}
      {profile && (
        <>
          <Divider style={styles.inset} />
          <Row leading="server" title={profile.name} description={serverAddress(profile.config)} trailing="open"
               onPress={() => openScreen("profiles")} />
        </>
      )}
      <View style={styles.action}>
        <Button
          mode={view.action.tonal ? "contained-tonal" : "contained"}
          icon={view.action.icon}
          onPress={() => runIntent(view.action.intent)}
          style={styles.button}
          contentStyle={styles.buttonContent}
          labelStyle={styles.buttonLabel}
        >
          {view.action.label}
        </Button>
      </View>
    </View>
  );
}

// The button's intent: connect to the active server, cancel or
// disconnect from any live state, or go add a first server.
async function runIntent(intent) {
  const st = useStore.getState();
  if (intent === "addServer") {
    st.openScreen("profiles");
    return;
  }
  if (intent === "stop") {
    st.dispatchTunnel({ kind: "stop" });
    try {
      await veil.stop();
    } catch (e) {
      console.warn("Veil: stopping the tunnel failed:", e);
    }
    return;
  }
  const config = st.editor.trim();
  if (!config) return;
  st.dispatchTunnel({ kind: "start" });
  try {
    await veil.start(config, st.settings);
  } catch (e) {
    st.dispatchTunnel({ kind: "fail", message: veil.errorText(e) });
  }
}

const uptime = (m) => m.uptime_s ?? 0;

// Time since core's handshake, so it survives the app being reopened.
function Elapsed() {
  const { colors } = useTheme();
  const seconds = useMetrics(uptime) ?? 0;
  return (
    <Text style={[styles.timer, { color: colors.onSurface }]} numberOfLines={1} adjustsFontSizeToFit maxFontSizeMultiplier={1}>
      {formatElapsed(seconds)}
    </Text>
  );
}

const sessionStats = (m) => ({ down: m.rate_rx_bps ?? 0, up: m.rate_tx_bps ?? 0, rtt: m.rtt_ms });

function SessionStats() {
  const stats = useMetrics(sessionStats);
  if (!stats) return null;
  return (
    <>
      <Divider style={styles.inset} />
      <View style={[styles.inset, styles.trio]}>
        <Stat value={formatRate(stats.down)} label="Download" />
        <Stat value={formatRate(stats.up)} label="Upload" />
        <Stat value={formatLatency(stats.rtt)} label="Latency" />
      </View>
    </>
  );
}

function Stat({ value, label }) {
  const { colors } = useTheme();
  return (
    <View style={styles.stat} accessible accessibilityLabel={`${label} ${value}`}>
      <Text style={[styles.statValue, { color: colors.onSurface }]} numberOfLines={1}>{value}</Text>
      <Text style={[styles.statLabel, { color: colors.onSurfaceVariant }]}>{label}</Text>
    </View>
  );
}

function ExportLogLink() {
  const { colors } = useTheme();
  const [note, exportLog] = useLogExport();
  return (
    <View style={styles.exportLog}>
      <Button mode="text" icon={ICONS.log} onPress={exportLog} textColor={colors.onSurface} compact>
        Export log
      </Button>
      {note ? <Text style={[styles.note, { color: colors.onSurfaceVariant }]}>{note}</Text> : null}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1 },
  state: { flex: 1 },
  stateContent: { paddingHorizontal: 24, paddingTop: 32, paddingBottom: 16 },
  headline: { fontSize: 57, lineHeight: 60, fontWeight: "700", letterSpacing: -1.6 },
  timer: { marginTop: 8, fontSize: 80, lineHeight: 84, fontWeight: "700", letterSpacing: -2.5, fontVariant: ["tabular-nums"] },
  detail: { marginTop: 12, fontSize: 16, lineHeight: 24, letterSpacing: 0.25 },
  progress: { marginTop: 24, height: 4, borderRadius: 2 },
  exportLog: { marginTop: 12, marginLeft: -12, alignItems: "flex-start" },
  note: { marginLeft: 12, fontSize: 14, lineHeight: 20 },
  inset: { marginHorizontal: 24 },
  trio: { flexDirection: "row", paddingVertical: 16 },
  stat: { flex: 1 },
  statValue: { fontSize: 22, lineHeight: 28, fontWeight: "500", letterSpacing: -0.2, fontVariant: ["tabular-nums"] },
  statLabel: { fontSize: 14, lineHeight: 20, letterSpacing: 0.25 },
  action: { paddingHorizontal: 16, paddingTop: 8, paddingBottom: 16 },
  button: { borderRadius: 32 },
  buttonContent: { height: 64 },
  buttonLabel: { fontSize: 18, lineHeight: 24 },
});
