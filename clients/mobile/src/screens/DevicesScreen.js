// The Devices screen under Settings: the user's devices as the
// connected node lists them (see ui/DeviceList.js).

import { ScrollView } from "react-native";

import { DeviceList } from "../ui/DeviceList";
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
