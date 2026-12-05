// Android: the installed apps, each with a switch that sends it around
// the VPN. The apps selected when the screen opened stay on top, so a
// row does not jump away when toggled.

import { useState } from "react";
import { FlatList, StyleSheet, View } from "react-native";
import { Searchbar, Text, useTheme } from "react-native-paper";
import { useQuery } from "@tanstack/react-query";

import { installedAppsQuery, patchSettings, useStore } from "../appStore";
import { toggleApp, visibleApps } from "../excludedApps";
import { SwitchRow } from "../ui/list";
import { SubScreen } from "../ui/SubScreen";

const NO_APPS = [];
const toggleExcludedApp = (packageName) =>
  patchSettings({ excludedApps: toggleApp(useStore.getState().settings.excludedApps ?? NO_APPS, packageName) });

export function ExcludedAppsScreen() {
  const { colors } = useTheme();
  const selected = useStore((s) => s.settings.excludedApps ?? NO_APPS);
  const [query, setQuery] = useState("");
  const [pinned] = useState(() => new Set(selected));
  const apps = useQuery(installedAppsQuery);

  const empty = apps.isPending ? "Loading apps…"
    : apps.isError ? "Couldn't read the installed apps."
    : "No apps match.";

  return (
    <SubScreen title="Apps that bypass the VPN">
      <FlatList
        keyboardShouldPersistTaps="handled"
        data={apps.data ? visibleApps(apps.data, query, pinned) : NO_APPS}
        keyExtractor={(a) => a.packageName}
        ListHeaderComponent={
          <>
            <Text style={[styles.note, { color: colors.onSurfaceVariant }]}>Takes effect on next connect</Text>
            <Searchbar style={styles.search} placeholder="Search apps" value={query} onChangeText={setQuery}
                       autoCorrect={false} autoCapitalize="none" />
          </>
        }
        ListEmptyComponent={<Text style={[styles.note, { color: colors.onSurfaceVariant }]}>{empty}</Text>}
        renderItem={({ item }) => (
          <SwitchRow
            leading={<AppAvatar label={item.label} />}
            title={item.label} titleNumberOfLines={1} titleEllipsizeMode="tail"
            description={item.packageName} descriptionNumberOfLines={1} descriptionEllipsizeMode="middle"
            value={selected.includes(item.packageName)}
            onValueChange={() => toggleExcludedApp(item.packageName)}
          />
        )}
      />
    </SubScreen>
  );
}

// The app's initial on a tile: Android gives no icon through the bridge.
function AppAvatar({ label }) {
  const { colors } = useTheme();
  return (
    <View style={[styles.avatar, { backgroundColor: colors.surfaceContainerHighest }]}>
      <Text style={[styles.initial, { color: colors.onSurfaceVariant }]}>{label.charAt(0).toUpperCase()}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  note: { paddingHorizontal: 24, paddingBottom: 8, fontSize: 14, lineHeight: 20, letterSpacing: 0.25 },
  search: { marginHorizontal: 16, marginTop: 4, marginBottom: 8 },
  avatar: { width: 40, height: 40, borderRadius: 12, alignItems: "center", justifyContent: "center" },
  initial: { fontSize: 16, fontWeight: "500" },
});
