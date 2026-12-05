// A screen under the connect screen: a small top app bar whose back
// arrow returns to the parent screen, over the screen's body.

import { StyleSheet, View } from "react-native";
import { Appbar, useTheme } from "react-native-paper";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { useStore } from "../appStore";

export function SubScreen({ title, children }) {
  const { colors } = useTheme();
  const { bottom } = useSafeAreaInsets();
  const goBack = useStore((s) => s.goBack);
  return (
    <View style={[styles.screen, { backgroundColor: colors.surface, paddingBottom: bottom }]}>
      <Appbar.Header>
        <Appbar.BackAction onPress={goBack} />
        <Appbar.Content title={title} />
      </Appbar.Header>
      {children}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1 },
});
