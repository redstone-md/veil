// The Material 3 segmented button, single select, with a check on the
// selected segment. Paper's own pads each segment 16dp a side, which
// leaves no room for four labels on a phone, so this one is drawn here.

import { StyleSheet, View } from "react-native";
import { Icon, Text, TouchableRipple, useTheme } from "react-native-paper";

import { ICONS } from "./icons";

// Grows the 40dp-tall segments to a 48dp touch target.
const TARGET_SLOP = { top: 4, bottom: 4 };

/** options: [{ value, label }]; value is the selected option's value. */
export function SegmentedButtons({ options, value, onValueChange, style }) {
  const { colors } = useTheme();
  return (
    <View accessibilityRole="radiogroup" style={[styles.group, { borderColor: colors.outline }, style]}>
      {options.map((option, i) => {
        const selected = option.value === value;
        const ink = selected ? colors.onSecondaryContainer : colors.onSurface;
        return (
          <TouchableRipple
            key={option.value}
            onPress={() => onValueChange(option.value)}
            accessibilityRole="radio"
            accessibilityState={{ checked: selected }}
            hitSlop={TARGET_SLOP}
            style={[
              styles.segment,
              i > 0 && { borderLeftWidth: 1, borderLeftColor: colors.outline },
              selected && { backgroundColor: colors.secondaryContainer },
            ]}
          >
            <View style={styles.content}>
              {selected ? <Icon source={ICONS.check} size={18} color={ink} /> : null}
              <Text style={[styles.label, { color: ink }]} numberOfLines={1} adjustsFontSizeToFit minimumFontScale={0.85}>
                {option.label}
              </Text>
            </View>
          </TouchableRipple>
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  group: { flexDirection: "row", height: 40, borderWidth: 1, borderRadius: 20, overflow: "hidden" },
  segment: { flex: 1, justifyContent: "center" },
  content: { flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 4, paddingHorizontal: 4 },
  label: { flexShrink: 1, fontSize: 14, lineHeight: 20, fontWeight: "500", letterSpacing: 0.1 },
});
