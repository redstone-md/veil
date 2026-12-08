// The connect screen: the tunnel's state set large, the session's
// numbers and the server near the bottom, one button under them. While
// the tunnel is up the whole screen turns green. At the device limit it
// lists the user's devices to free a slot; a server with several
// groups adds a group picker under the server row.

import { ScrollView, StyleSheet, View, useColorScheme } from "react-native";
import Animated from "react-native-reanimated";
import { Appbar, Button, Divider, ProgressBar, Text, ThemeProvider, useTheme } from "react-native-paper";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import * as veil from "../veil";
import { activeProfile, chooseGroup, connect, useMetrics, useStore } from "../appStore";
import { formatElapsed, formatLatency, formatRate } from "../format";
import { groupsOf, nodeChoice, serverAddress } from "../shareLink";
import { connectView, isLive } from "../tunnelStatus";
import { DeviceList } from "../ui/DeviceList";
import { ICONS } from "../ui/icons";
import { APPEAR, CSS_EASE_OUT, DURATION } from "../ui/motion";
import { Row } from "../ui/list";
import { MenuRow } from "../ui/MenuRow";
import { useLogExport } from "../ui/useLogExport";
import { appTheme, connectedTheme } from "../ui/theme";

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
    // The green of a live tunnel washes in and out rather than switching.
    <Animated.View style={[styles.screen, styles.wash, { backgroundColor: colors.surface, paddingBottom: bottom }]}>
      <Appbar.Header style={styles.clear}>
        <Appbar.Content title="Veil" />
        <Appbar.Action icon={ICONS.settings} accessibilityLabel="Settings" onPress={() => openScreen("settings")} />
      </Appbar.Header>

      <ScrollView style={styles.state} contentContainerStyle={styles.stateContent}>
        <View style={styles.inset}>
          {/* Display type at 57 is past any scaled body size; larger would break "Connecting" mid-word. */}
          <Text style={[styles.headline, { color: colors.onSurface }]} maxFontSizeMultiplier={1} accessibilityRole="header">
            {view.title}
          </Text>
          {phase === "connected" && <Animated.View {...APPEAR}><Elapsed /></Animated.View>}
          {view.detail ? (
            <Animated.View {...APPEAR}>
              <Text style={[styles.detail, { color: colors.onSurfaceVariant }]}>{view.detail}</Text>
            </Animated.View>
          ) : null}
          {view.progress && (
            <Animated.View {...APPEAR}>
              <ProgressBar indeterminate color={colors.primary} style={[styles.progress, { backgroundColor: colors.secondaryContainer }]} />
            </Animated.View>
          )}
          {phase === "error" && <Animated.View {...APPEAR}><ExportLogLink /></Animated.View>}
        </View>
        {phase === "limited" && (
          <Animated.View {...APPEAR} style={styles.devices}>
            <DeviceList />
          </Animated.View>
        )}
      </ScrollView>

      {phase === "connected" && <Animated.View {...APPEAR}><SessionStats /></Animated.View>}
      {profile && (
        <>
          <Divider style={styles.inset} />
          <Row leading="server" title={profile.name} description={serverAddress(profile.config)} trailing="open"
               onPress={() => openScreen("profiles")} />
          <GroupRow profile={profile} />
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
    </Animated.View>
  );
}

// Auto and each of the server's groups, when it has more than one. The
// choice applies on the next connect, so it is fixed while live.
function GroupRow({ profile }) {
  const live = useStore((s) => isLive(s.tunnel));
  const groups = groupsOf(profile.config);
  if (groups.length < 2) return null;
  return (
    <MenuRow
      leading="group"
      title="Server group"
      options={[{ value: "", label: "Auto" }, ...groups.map((g) => ({ value: g, label: g }))]}
      value={nodeChoice(profile).group}
      onValueChange={chooseGroup}
      disabled={live}
    />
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
  await connect();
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
  wash: { transitionProperty: "backgroundColor", transitionDuration: DURATION.medium, transitionTimingFunction: CSS_EASE_OUT },
  clear: { backgroundColor: "transparent" },
  state: { flex: 1 },
  stateContent: { paddingTop: 32, paddingBottom: 16 },
  devices: { marginTop: 16 },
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
