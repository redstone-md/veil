// A list row that shows the chosen option and opens a menu of the
// others under it: Material 3's exposed dropdown, set as a list row.

import { useState } from "react";
import { StyleSheet } from "react-native";
import { Menu } from "react-native-paper";

import { ICONS } from "./icons";
import { Row } from "./list";

/**
 * options: [{ value, label }]; value is the chosen option's value. A
 * disabled row shows the choice dimmed and opens nothing.
 */
export function MenuRow({ leading, title, options, value, onValueChange, disabled = false }) {
  const [open, setOpen] = useState(false);
  const chosen = options.find((o) => o.value === value) ?? options[0];
  const choose = (option) => {
    setOpen(false);
    onValueChange(option);
  };
  return (
    <Menu
      visible={open}
      onDismiss={() => setOpen(false)}
      anchorPosition="bottom"
      anchor={
        <Row
          leading={leading}
          title={title}
          description={chosen.label}
          trailing="dropdown"
          onPress={disabled ? undefined : () => setOpen(true)}
          accessibilityRole="button"
          accessibilityState={{ disabled, expanded: open }}
          style={disabled && styles.disabled}
        />
      }
    >
      {options.map((o) => (
        <Menu.Item
          key={o.value}
          title={o.label}
          trailingIcon={o.value === chosen.value ? ICONS.check : undefined}
          accessibilityState={{ selected: o.value === chosen.value }}
          onPress={() => choose(o.value)}
        />
      ))}
    </Menu>
  );
}

const styles = StyleSheet.create({
  // Material 3's disabled content opacity.
  disabled: { opacity: 0.38 },
});
