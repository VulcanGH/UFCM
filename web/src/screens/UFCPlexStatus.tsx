/* Copyright (c) 2026, UFC Manager contributors. SPDX-License-Identifier: GPL-2.0-or-later */

import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { APIClient } from "@api/APIClient";
import type { UFCPlexStatus as PlexStatus } from "@app/types/UFCProcessing";
import { ufcPlexStatusKey } from "../hooks/useUFCPlexStatuses";
import { compactButton } from "./UFCCompact";

const stateLabels: Record<string, string> = {
  removing: "Removing dummy file",
  scan_pending: "Plex scan queued",
  scan_requested: "Plex scan queued",
  scanning: "Checking Plex scan",
  scanning_manual: "Checking Plex scan",
  scan_review: "Plex scan needs review",
  trash_ready: "Plex trash ready to clear",
  trash_pending: "Checking Plex trash",
  purging: "Verifying Plex trash",
  trash_review: "Plex cleanup needs review",
};

export function UFCPlexStatus({ eventID, status, controls = false, badges = true }: {
  eventID: string;
  status?: PlexStatus;
  controls?: boolean;
  badges?: boolean;
}) {
  const client = useQueryClient();
  const [confirmTrash, setConfirmTrash] = useState(false);
  const action = useMutation({
    mutationFn: (choice: "scan" | "trash") => APIClient.ufc.queuePlexAction(eventID, choice),
    onSuccess: () => {
      setConfirmTrash(false);
      void client.invalidateQueries({ queryKey: ufcPlexStatusKey });
      void client.invalidateQueries({ queryKey: ["ufc", "library-coverage"] });
    },
  });
  const label = stateLabels[status?.state ?? ""];
  const review = status?.state?.endsWith("_review");
  const badge = "rounded px-2 py-0.5 text-xs";

  return <>
    {badges && status?.dummy_present && <span className={`${badge} bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300`}>Dummy file present</span>}
    {badges && label && <span className={`${badge} ${review ? "bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300" : "bg-blue-100 text-blue-800 dark:bg-blue-950 dark:text-blue-300"}`}>{label}</span>}
    {controls && status?.action === "scan" && <button type="button" className={compactButton} disabled={action.isPending} onClick={() => action.mutate("scan")}>{review ? "Retry Plex update" : "Scan Plex"}</button>}
    {controls && status?.action === "trash" && <button type="button" className={compactButton} disabled={action.isPending} onClick={() => setConfirmTrash(true)}>Empty Plex trash</button>}
    {controls && status?.action === "trash" && confirmTrash && <div className="w-full space-y-2 text-xs" role="alert">
      <p>Empty trash for the configured Plex library? UFCM checks that the retired dummy is the only unavailable media before requesting the purge.</p>
      <button type="button" className={`${compactButton} mr-2`} disabled={action.isPending} onClick={() => action.mutate("trash")}>Confirm empty trash</button>
      <button type="button" disabled={action.isPending} onClick={() => setConfirmTrash(false)}>Cancel</button>
    </div>}
    {action.error && <p role="alert" className="text-xs">Could not queue the Plex action. {action.error.message}</p>}
  </>;
}
