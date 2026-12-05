// Profiles: the servers added so far, one of them the one Connect
// uses, and the ways to add another.

import { useState } from "react";
import { ScrollView, StyleSheet, View } from "react-native";
import { IconButton, Menu, RadioButton, Text, useTheme } from "react-native-paper";

import { dropProfile, selectProfileId, useStore } from "../appStore";
import { pasteFromClipboard } from "../profileImport";
import { serverAddress } from "../shareLink";
import { ICONS } from "../ui/icons";
import { Row, Subheader } from "../ui/list";
import { SubScreen } from "../ui/SubScreen";
import { ScanQrRow } from "./QrScanner";

export function ProfilesScreen() {
  const { colors } = useTheme();
  const profiles = useStore((s) => s.profiles);
  const activeId = useStore((s) => s.activeId);

  return (
    <SubScreen title="Profiles">
      <ScrollView>
        {profiles.map((p) => <ProfileRow key={p.id} profile={p} selected={p.id === activeId} />)}
        <Subheader>Add a server</Subheader>
        <Row leading="paste" title="Paste from clipboard" onPress={pasteFromClipboard} />
        <ScanQrRow />
        <Text style={[styles.note, { color: colors.onSurfaceVariant }]}>
          Opening a veil:// link on this phone also adds a server.
        </Text>
      </ScrollView>
    </SubScreen>
  );
}

// The row selects the server. Screen readers reach Delete as an action
// on the row, since an accessible row hides the buttons inside it.
function ProfileRow({ profile, selected }) {
  const [menuOpen, setMenuOpen] = useState(false);
  const select = () => selectProfileId(profile.id);
  const remove = () => {
    setMenuOpen(false);
    dropProfile(profile.id);
  };
  return (
    <Row
      title={profile.name}
      description={serverAddress(profile.config)}
      onPress={select}
      accessibilityRole="radio"
      accessibilityState={{ checked: selected }}
      accessibilityActions={[{ name: "delete", label: "Delete" }]}
      onAccessibilityAction={({ nativeEvent }) => nativeEvent.actionName === "delete" && remove()}
      leading={
        <View pointerEvents="none" importantForAccessibility="no-hide-descendants" accessibilityElementsHidden>
          <RadioButton.Android value={profile.id} status={selected ? "checked" : "unchecked"} />
        </View>
      }
      trailing={
        <Menu
          visible={menuOpen}
          onDismiss={() => setMenuOpen(false)}
          anchor={<IconButton icon={ICONS.more} accessibilityLabel={`More for ${profile.name}`} onPress={() => setMenuOpen(true)} />}
        >
          <Menu.Item leadingIcon={ICONS.delete} title="Delete" onPress={remove} />
        </Menu>
      }
    />
  );
}

const styles = StyleSheet.create({
  note: { paddingHorizontal: 24, paddingTop: 8, paddingBottom: 16, fontSize: 14, lineHeight: 20, letterSpacing: 0.25 },
});
