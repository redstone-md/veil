// Veil mobile: one connect screen, with Settings (and under it the
// user's devices and, on Android, the apps that bypass the VPN) and
// Profiles under it.
//
// State lives in ./src/appStore.js (Zustand) beside a TanStack
// QueryClient; screens subscribe only to the slices they read. The
// theme is Material 3 through react-native-paper and follows the
// system's light or dark setting.

import { useEffect } from "react";
import { BackHandler, StyleSheet, View, useColorScheme } from "react-native";
import Animated, { LayoutAnimationConfig } from "react-native-reanimated";
import { StatusBar } from "expo-status-bar";
import MaterialCommunityIcons from "@expo/vector-icons/MaterialCommunityIcons";
import { PaperProvider, useTheme } from "react-native-paper";
import { SafeAreaProvider } from "react-native-safe-area-context";
import { QueryClientProvider } from "@tanstack/react-query";

import * as veil from "./src/veil";
import { useLinkImport } from "./src/profileImport";
import { bootPersistedState, queryClient, takeEvent, useMetricsPoll, useStore } from "./src/appStore";
import { SCREEN } from "./src/ui/motion";
import { appTheme } from "./src/ui/theme";
import { ConnectScreen } from "./src/screens/ConnectScreen";
import { DevicesScreen } from "./src/screens/DevicesScreen";
import { ExcludedAppsScreen } from "./src/screens/ExcludedAppsScreen";
import { ProfilesScreen } from "./src/screens/ProfilesScreen";
import { SettingsScreen } from "./src/screens/SettingsScreen";

const SCREENS = {
  connect: ConnectScreen,
  settings: SettingsScreen,
  profiles: ProfilesScreen,
  apps: ExcludedAppsScreen,
  devices: DevicesScreen,
};

// Paper draws every icon by name from this one font.
const paperSettings = {
  icon: ({ name, color, size }) => <MaterialCommunityIcons name={name} color={color} size={size} />,
};

export default function App() {
  const scheme = useColorScheme();
  return (
    <SafeAreaProvider>
      <PaperProvider theme={appTheme(scheme)} settings={paperSettings}>
        <QueryClientProvider client={queryClient}>
          <StatusBar style="auto" />
          <Root />
        </QueryClientProvider>
      </PaperProvider>
    </SafeAreaProvider>
  );
}

function Root() {
  useEffect(() => {
    bootPersistedState();
    // Core's events, for the lifetime of the app.
    return veil.onEvent(takeEvent);
  }, []);

  // Android's back button and gesture walk back up to the connect screen.
  useEffect(() => {
    const sub = BackHandler.addEventListener("hardwareBackPress", () => useStore.getState().goBack());
    return () => sub.remove();
  }, []);

  // veil:// links opened from other apps.
  useLinkImport();
  useMetricsPoll();

  const screen = useStore((s) => s.screen);
  const direction = useStore((s) => s.direction);
  const Screen = SCREENS[screen];
  const { colors } = useTheme();
  // Keyed by screen, so a move mounts the new one as the old one leaves
  // (ui/motion.js); the first screen just appears. The stage carries the
  // theme background: between the two screens nothing else covers the
  // native window, which is light.
  return (
    <LayoutAnimationConfig skipEntering>
      <View style={[styles.stage, { backgroundColor: colors.background }]}>
        <Animated.View key={screen} style={StyleSheet.absoluteFill} {...SCREEN[direction]}>
          <Screen />
        </Animated.View>
      </View>
    </LayoutAnimationConfig>
  );
}

const styles = StyleSheet.create({
  stage: { flex: 1 },
});
