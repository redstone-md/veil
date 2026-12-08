// The user's devices as the connected node lists them: the Devices
// screen under Settings, and the list the connect screen shows at the
// device limit. Remove frees a device's slot; on this device it signs
// out, after asking.

import { Alert, ScrollView, StyleSheet, View } from "react-native";
import { Button, ProgressBar, useTheme } from "react-native-paper";
import { useMutation } from "@tanstack/react-query";

import * as veil from "../veil";
import { removeOtherDevice, signOutDevice, useDevices } from "../appStore";
import { lastSeen, sortDevices } from "../devices";
import { ICONS } from "../ui/icons";
import { Note, Row } from "../ui/list";
import { SubScreen } from "../ui/SubScreen";

export function DevicesScreen() {
  return (
    <SubScreen title="Devices">
      <ScrollView>
        <DeviceList />
      </ScrollView>
    </SubScreen>
  );
}

// Grows the 40dp-tall button to a 48dp touch target.
const TARGET_SLOP = { top: 4, bottom: 4 };

const confirmSignOut = (signOut) =>
  Alert.alert("Sign out this device?", "Veil disconnects and frees this device's slot. Connecting again takes a slot.", [
    { text: "Cancel", style: "cancel" },
    { text: "Sign out", style: "destructive", onPress: signOut },
  ]);

/** The device list with its loading, failed and empty states. */
export function DeviceList() {
  const { colors } = useTheme();
  const { data, error, isPending, refetch, enabled } = useDevices();
  const removal = useMutation({
    mutationFn: (device) => (device.current ? signOutDevice(device) : removeOtherDevice(device)),
    onError: (e, device) => Alert.alert(device.current ? "Couldn't sign out" : "Couldn't remove the device", veil.errorText(e)),
  });
  const remove = (device) => (device.current ? confirmSignOut(() => removal.mutate(device)) : removal.mutate(device));

  if (!enabled) return <Note>Connect to see your devices.</Note>;
  if (isPending) {
    return (
      <ProgressBar indeterminate color={colors.primary} accessibilityLabel="Loading devices"
                   style={[styles.progress, { backgroundColor: colors.secondaryContainer }]} />
    );
  }
  if (error) {
    return (
      <View>
        <Note>{veil.errorText(error)}</Note>
        <Button mode="text" icon={ICONS.retry} onPress={() => refetch()} style={styles.retry} textColor={colors.onSurface}>
          Try again
        </Button>
      </View>
    );
  }
  if (data.length === 0) return <Note>No devices yet.</Note>;
  const now = Date.now();
  return sortDevices(data).map((d) => (
    <DeviceRow key={d.id} device={d} now={now} busy={removal.isPending} onRemove={() => remove(d)} />
  ));
}

// Screen readers reach Remove as an action on the row, since an
// accessible row hides the button inside it.
function DeviceRow({ device, now, busy, onRemove }) {
  const { colors } = useTheme();
  const name = device.name || "Unnamed device";
  const action = device.current ? "Sign out" : "Remove";
  return (
    <Row
      leading="device"
      title={name}
      titleNumberOfLines={2}
      description={device.current ? "This device" : lastSeen(device.last_seen, now)}
      accessibilityActions={busy ? [] : [{ name: "remove", label: action }]}
      onAccessibilityAction={({ nativeEvent }) => nativeEvent.actionName === "remove" && onRemove()}
      trailing={
        <Button mode="text" compact disabled={busy} onPress={onRemove} textColor={colors.onSurface}
                hitSlop={TARGET_SLOP} accessibilityLabel={`${action} ${name}`}>
          {action}
        </Button>
      }
    />
  );
}

const styles = StyleSheet.create({
  progress: { marginHorizontal: 24, marginVertical: 16, height: 4, borderRadius: 2 },
  retry: { alignSelf: "flex-start", marginLeft: 12 },
});
