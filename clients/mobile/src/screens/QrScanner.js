// "Scan QR code": asks for the camera on first use, then scans in a
// full-screen camera and offers the link in the first code it reads.

import { useRef, useState } from "react";
import { Alert, Linking, Modal, StyleSheet, View } from "react-native";
import { Button, useTheme } from "react-native-paper";
import { CameraView, useCameraPermissions } from "expo-camera";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { offerImport } from "../profileImport";
import { Row } from "../ui/list";

export function ScanQrRow() {
  const [permission, requestPermission] = useCameraPermissions();
  const [scanning, setScanning] = useState(false);

  const onPress = async () => {
    const { granted } = permission?.granted ? permission : await requestPermission();
    if (granted) setScanning(true);
    else Alert.alert("Camera access is off", "Allow Veil to use the camera to scan a QR code.", [
      { text: "Cancel", style: "cancel" },
      { text: "Open settings", onPress: () => Linking.openSettings() },
    ]);
  };

  return (
    <>
      <Row leading="scan" title="Scan QR code" onPress={onPress} />
      {scanning && <QrScanner onClose={() => setScanning(false)} />}
    </>
  );
}

// The camera reports a code on every frame, so reports after the first are dropped.
function QrScanner({ onClose }) {
  const { colors } = useTheme();
  const insets = useSafeAreaInsets();
  const scanned = useRef(false);
  const onBarcodeScanned = ({ data }) => {
    if (scanned.current) return;
    scanned.current = true;
    onClose();
    offerImport(data);
  };
  return (
    <Modal animationType="slide" onRequestClose={onClose} statusBarTranslucent navigationBarTranslucent>
      <View style={[styles.scanner, { backgroundColor: colors.surface, paddingTop: insets.top + 16, paddingBottom: insets.bottom + 16 }]}>
        <CameraView style={styles.camera} facing="back"
                    barcodeScannerSettings={{ barcodeTypes: ["qr"] }} onBarcodeScanned={onBarcodeScanned} />
        <Button mode="contained-tonal" onPress={onClose} style={styles.cancel} contentStyle={styles.cancelContent}>
          Cancel
        </Button>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  scanner: { flex: 1, paddingHorizontal: 16 },
  camera: { flex: 1, borderRadius: 28, overflow: "hidden" },
  cancel: { marginTop: 16, borderRadius: 28 },
  cancelContent: { height: 56 },
});
