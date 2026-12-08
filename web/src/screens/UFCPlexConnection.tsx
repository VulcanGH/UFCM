/* Copyright (c) 2026, UFC Manager contributors. SPDX-License-Identifier: GPL-2.0-or-later */

import { ArrowPathIcon, TvIcon } from "@heroicons/react/24/outline";
import { useQuery } from "@tanstack/react-query";
import { APIClient } from "@api/APIClient";
import { UFCActionButton } from "./UFCActionButton";
import { compactButton } from "./UFCCompact";

export function UFCPlexConnection() {
  const connection = useQuery({
    queryKey: ["ufc", "plex-connection"],
    queryFn: APIClient.ufc.plexConnection,
    retry: false,
  });
  const checking = connection.isPending || connection.isFetching;
  const connected = !connection.isError && connection.data?.connected;
  const status = checking ? "Checking…" : connected ? "Connected" : "Disconnected";
  const tone = checking ? "bg-gray-100 text-gray-600 dark:bg-gray-750 dark:text-gray-300"
    : connected ? "bg-green-100 text-green-800 dark:bg-green-950 dark:text-green-300"
    : "bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300";
  const message = checking ? "Verifying access to Plex Media Server."
    : connection.isError ? "UFCM could not check the Plex connection." : connection.data?.message;

  return <section aria-label="Plex connection" className="flex flex-wrap items-center justify-between gap-4 rounded-lg border border-gray-200 bg-gray-50 p-4 dark:border-gray-700 dark:bg-gray-815">
    <div className="flex min-w-0 items-start gap-3">
      <div className="grid size-10 shrink-0 place-items-center rounded-lg bg-white text-gray-500 ring-1 ring-gray-200 dark:bg-gray-800 dark:text-gray-300 dark:ring-gray-700">
        <TvIcon className="size-5" aria-hidden="true" />
      </div>
      <div className="space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-sm font-semibold">Plex</h3>
          <span role="status" className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ${tone}`}>
            <span className="size-1.5 rounded-full bg-current" aria-hidden="true" />
            <span className="sr-only">Plex: </span>{status}
          </span>
        </div>
        <p className="text-sm text-gray-600 dark:text-gray-400">{message}</p>
      </div>
    </div>
    <UFCActionButton type="button" busy={checking} onClick={() => void connection.refetch()} className={`${compactButton} inline-flex items-center gap-1.5`}>
      <ArrowPathIcon className={`size-4 ${checking ? "motion-safe:animate-spin" : ""}`} aria-hidden="true" />
      Check connection
    </UFCActionButton>
  </section>;
}
