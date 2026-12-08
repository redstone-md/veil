// Material 3 list rows on Paper's List, inset to the screens' 24dp edge:
// a section label, a row with a leading icon, a row that is a switch,
// and a note under them.

import { StyleSheet, View } from "react-native";
import { List, Text, useTheme } from "react-native-paper";

import { ICONS } from "./icons";
import { Switch } from "./Switch";

export function Subheader({ children }) {
  return <List.Subheader style={styles.subheader}>{children}</List.Subheader>;
}

/**
 * A list row. leading and trailing are each a key of ICONS, drawn as
 * that icon, or a node. A trailing "open" leads to a screen in the
 * app, "external" to one outside it.
 */
export function Row({ leading, trailing, style, ...props }) {
  return (
    <List.Item
      descriptionNumberOfLines={4}
      {...props}
      style={[styles.row, style]}
      titleStyle={styles.title}
      left={leading ? (p) => <Slot {...p} content={leading} /> : undefined}
      right={trailing ? (p) => <Slot {...p} content={trailing} /> : undefined}
    />
  );
}

function Slot({ content, color, style }) {
  if (typeof content === "string") return <List.Icon color={color} style={style} icon={ICONS[content]} />;
  return <View style={style}>{content}</View>;
}

/** A row whose whole surface toggles value; the switch shows it. */
export function SwitchRow({ value, onValueChange, disabled = false, ...props }) {
  return (
    <Row
      {...props}
      onPress={disabled ? undefined : () => onValueChange(!value)}
      accessibilityRole="switch"
      accessibilityState={{ checked: value, disabled }}
      trailing={<Switch value={value} disabled={disabled} />}
    />
  );
}

/** A line of supporting text at the screens' edge. */
export function Note({ children }) {
  const { colors } = useTheme();
  return <Text style={[styles.note, { color: colors.onSurfaceVariant }]}>{children}</Text>;
}

const styles = StyleSheet.create({
  note: { paddingHorizontal: 24, paddingTop: 8, paddingBottom: 16, fontSize: 14, lineHeight: 20, letterSpacing: 0.25 },
  subheader: { paddingHorizontal: 24, paddingTop: 16, paddingBottom: 8, fontSize: 14, fontWeight: "500", letterSpacing: 0.1 },
  row: { paddingLeft: 8, minHeight: 56 },
  title: { fontSize: 16, letterSpacing: 0.5 },
});
