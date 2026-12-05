// The Material 3 switch: a check on the selected thumb, which grows as
// it slides. React Native's own Switch draws the older Android style,
// so this one is drawn here. It only shows the state; the list row it
// sits in takes the press and carries the switch role.

import { useEffect, useState } from "react";
import { Animated, Easing, StyleSheet, View } from "react-native";
import { Icon, useTheme } from "react-native-paper";

import { ICONS } from "./icons";

const THUMB = 24;
const OFF_SCALE = 16 / THUMB;

export function Switch({ value, disabled = false }) {
  const { colors } = useTheme();
  const [progress] = useState(() => new Animated.Value(value ? 1 : 0));

  // Animated runs outside React: start the slide when value changes.
  useEffect(() => {
    Animated.timing(progress, {
      toValue: value ? 1 : 0, duration: 150, easing: Easing.out(Easing.cubic), useNativeDriver: true,
    }).start();
  }, [value, progress]);

  const thumb = {
    backgroundColor: value ? colors.onPrimary : colors.outline,
    transform: [
      { translateX: progress.interpolate({ inputRange: [0, 1], outputRange: [2, 22] }) },
      { scale: progress.interpolate({ inputRange: [0, 1], outputRange: [OFF_SCALE, 1] }) },
    ],
  };
  return (
    <View
      importantForAccessibility="no-hide-descendants"
      accessibilityElementsHidden
      style={[
        styles.track,
        value
          ? { backgroundColor: colors.primary, borderColor: colors.primary }
          : { backgroundColor: colors.surfaceContainerHighest, borderColor: colors.outline },
        disabled && styles.disabled,
      ]}
    >
      <Animated.View style={[styles.thumb, thumb]}>
        {value ? <Icon source={ICONS.check} size={16} color={colors.primary} /> : null}
      </Animated.View>
    </View>
  );
}

const styles = StyleSheet.create({
  track: { width: 52, height: 32, borderRadius: 16, borderWidth: 2, justifyContent: "center" },
  thumb: { width: THUMB, height: THUMB, borderRadius: THUMB / 2, alignItems: "center", justifyContent: "center" },
  disabled: { opacity: 0.38 },
});
