import { useState } from "react";

import * as veil from "../veil";

/**
 * Shares the tunnel's session log. Returns [note, exportLog]: note is
 * what to show by the control that exported, a failure or "Not
 * available yet" on a platform with no log, else undefined.
 */
export function useLogExport() {
  const [note, setNote] = useState();
  const exportLog = async () => {
    try {
      setNote(await veil.exportLog());
    } catch (e) {
      setNote(veil.errorText(e));
    }
  };
  return [note, exportLog];
}
