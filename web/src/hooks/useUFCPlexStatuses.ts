/* Copyright (c) 2026, UFC Manager contributors. SPDX-License-Identifier: GPL-2.0-or-later */

import { useEffect, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { APIClient } from "@api/APIClient";

export const ufcPlexStatusKey = ["ufc", "plex-status"];

export function useUFCPlexStatuses() {
  const client = useQueryClient();
  const result = useQuery({ queryKey: ufcPlexStatusKey, queryFn: APIClient.ufc.plexStatuses, refetchInterval: 5000, retry: false });
  const previous = useRef(result.data);
  useEffect(() => {
    if (previous.current && previous.current !== result.data) {
      void client.invalidateQueries({ queryKey: ["ufc", "library-coverage"] });
    }
    previous.current = result.data;
  }, [client, result.data]);
  return result;
}
