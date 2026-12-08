/* Copyright (c) 2026, UFC Manager contributors. SPDX-License-Identifier: GPL-2.0-or-later */

import { UFCDownloadRecovery } from "./UFCDownloadRecovery";
import { UFCProcessingJob } from "./UFCProcessingJob";
import { UFCActionButton } from "./UFCActionButton";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { APIClient } from "@api/APIClient";
import { componentNames } from "@utils/ufcComponents";
import { Section } from "./settings/_components";
import { compactButton, compactDangerButton } from "./UFCCompact";
import { UFCPlexStatus } from "./UFCPlexStatus";
import { useUFCPlexStatuses } from "../hooks/useUFCPlexStatuses";

const statusLabel = (value: string) => value.replaceAll("_", " ").replace(/\b\w/g, letter => letter.toUpperCase());

export function UFCDownloads() {
	const [removing, setRemoving] = useState<string>();
  const [clearAll, setClearAll] = useState(false);
  const [previewID, setPreviewID] = useState<string>();
  const [detailsID, setDetailsID] = useState<string>();
  const [copyConfirmationID, setCopyConfirmationID] = useState<string>();
  const jobs = useQuery({ queryKey: ["ufc", "downloads"], queryFn: APIClient.ufc.downloads, refetchInterval: 2000, retry: false });
  const processingJobs = useQuery({ queryKey: ["ufc", "processing-jobs"], queryFn: APIClient.ufc.processingJobs, refetchInterval: 2000, retry: false });
  const plex = useUFCPlexStatuses();
  const preview = useMutation({ mutationFn: APIClient.ufc.previewProcessing });
  const refresh = useMutation({ mutationFn: APIClient.ufc.reconcileDownloads, onSuccess: () => { setPreviewID(undefined); setDetailsID(undefined); setCopyConfirmationID(undefined); preview.reset(); void jobs.refetch(); void processingJobs.refetch(); } });
  const remove = useMutation({ mutationFn: (id: string) => APIClient.ufc.removeDownload(id), onSuccess: () => { setRemoving(undefined); void jobs.refetch(); } });
  const clear = useMutation({ mutationFn: async () => { for (const job of jobs.data ?? []) await APIClient.ufc.removeDownload(job.id); }, onSuccess: () => { setClearAll(false); }, onSettled: () => { void jobs.refetch(); } });
  const copy = useMutation({ mutationFn: APIClient.ufc.queueProcessing, onSuccess: () => { setCopyConfirmationID(undefined); void processingJobs.refetch(); } });
  return <section aria-label="UFC Downloads" className="text-gray-900 dark:text-gray-100"><Section title="Downloads" description="Track SAB downloads, verified Library copies and source cleanup." rightSide={<div className="flex gap-2"><button type="button" disabled={!jobs.data?.length || clear.isPending || remove.isPending} onClick={() => { clear.reset(); setClearAll(true); }} className="rounded-md border border-gray-300 px-4 py-2 text-sm font-medium text-gray-600 hover:text-red-600 focus-visible:text-red-600 disabled:opacity-50 dark:border-gray-700 dark:text-gray-300 dark:hover:text-red-400">Clear All</button><UFCActionButton busy={refresh.isPending} type="button" disabled={refresh.isPending} onClick={() => refresh.mutate()} className="rounded-md border border-gray-300 px-4 py-2 text-sm font-medium text-gray-600 hover:text-blue-600 focus-visible:text-blue-600 disabled:opacity-50 dark:border-gray-700 dark:text-gray-300 dark:hover:text-blue-500">{refresh.isPending ? "Refreshing…" : "Refresh"}</UFCActionButton></div>}>
    <div className="space-y-3 sm:px-2">
      {clearAll && <div role="alert" className="space-y-2 text-sm"><p>Remove all displayed download cards? History, SAB jobs and files are kept.</p><button type="button" disabled={clear.isPending} onClick={() => clear.mutate()} className={compactDangerButton}>Confirm Clear All</button><button type="button" disabled={clear.isPending} onClick={() => setClearAll(false)} className={compactButton}>Cancel</button>{clear.error && <p>Some cards could not be removed. Retry to clear the remaining cards.</p>}</div>}
      {jobs.isPending && <p role="status">Loading downloads…</p>}
      {jobs.error && <p role="alert">Could not load download history. {jobs.error.message}</p>}
      {refresh.error && <p role="alert">Could not refresh remote status. {refresh.error.message}</p>}
      {jobs.data?.length === 0 && <p>No downloads tracked. Use Manual Search on an event to select a matching NZB release.</p>}
      {jobs.data?.map(job => {
        const copyJob = processingJobs.data?.find(item => item.acquisition_id === job.id);
        const activeFile = copyJob?.files.find(file => file.state === "staging" || file.state === "published");
        const verifying = copyJob?.state === "running" && activeFile &&
          (activeFile.state === "published" || activeFile.copied_bytes >= activeFile.size);
        const copyLabel = copyJob?.state === "completed" ? "Verified"
          : verifying ? "Verifying"
          : copyJob?.state === "running" && activeFile ? "Copying"
          : statusLabel(copyJob?.state ?? "");
        return <article key={job.id} className="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-gray-700">
        <div className="flex items-center justify-between gap-4"><div className="min-w-0 space-y-2"><h3 className="min-w-0 break-words font-medium">{job.title}</h3><div className="flex flex-wrap gap-1.5 text-xs"><span className="rounded bg-gray-100 px-2 py-0.5 dark:bg-gray-750">{componentNames([job.component])}</span><span className="rounded bg-gray-100 px-2 py-0.5 dark:bg-gray-750">{job.client_name}</span><span className="rounded bg-gray-100 px-2 py-0.5 dark:bg-gray-750">{statusLabel(job.state)}{job.state !== "completed" && ` · ${Math.round(job.percent)}%`}</span>{copyJob && <span className={`rounded px-2 py-0.5 ${copyJob.state === "completed" ? "bg-green-100 text-green-800 dark:bg-green-950 dark:text-green-300" : "bg-blue-100 text-blue-800 dark:bg-blue-950 dark:text-blue-300"}`}>{copyLabel}</span>}{copyJob?.cleanup_state === "done" && <span className="rounded bg-green-100 px-2 py-0.5 text-green-800 dark:bg-green-950 dark:text-green-300">Source Deleted</span>}{copyJob?.cleanup_state === "needs_review" && <span className="rounded bg-amber-100 px-2 py-0.5 text-amber-800 dark:bg-amber-950 dark:text-amber-300">Cleanup Needs Review</span>}{copyJob?.cleanup_requested && copyJob.cleanup_state === "disabled" && <span className="rounded bg-gray-100 px-2 py-0.5 dark:bg-gray-750">Cleanup Planned</span>}{plex.data?.[job.event_id] && <UFCPlexStatus eventID={job.event_id} status={plex.data[job.event_id]} />}</div></div><div className="flex shrink-0 flex-wrap justify-end gap-1.5"><button type="button" aria-expanded={detailsID === job.id} onClick={() => setDetailsID(detailsID === job.id ? undefined : job.id)} className={compactButton}>Details</button>{job.state === "completed" && copyJob?.state !== "completed" && <button type="button" onClick={() => { if (previewID === job.id) { setPreviewID(undefined); setCopyConfirmationID(undefined); preview.reset(); } else { setPreviewID(job.id); setCopyConfirmationID(undefined); preview.reset(); preview.mutate(job.id); } }} className={compactButton}>{previewID === job.id ? "Close Preview" : preview.isPending ? "Previewing" : "Preview"}</button>}<button type="button" disabled={remove.isPending || clear.isPending} onClick={() => { remove.reset(); setRemoving(job.id); }} className={compactDangerButton}>Remove</button></div></div>
        {removing === job.id && <div role="alert" className="space-y-2 rounded-md border border-gray-300 p-3 text-sm dark:border-gray-700"><p>Remove this card? SABnzbd jobs and disk files stay unchanged. History and duplicate protection are retained.</p><div className="flex gap-3"><button type="button" disabled={remove.isPending} onClick={() => remove.mutate(job.id)} className={compactDangerButton}>Confirm Remove</button><button type="button" disabled={remove.isPending} onClick={() => setRemoving(undefined)} className={compactButton}>Cancel</button></div>{remove.error && <p>Could not remove download. {remove.error.message}</p>}</div>}
        {detailsID === job.id && <section aria-label="Download Details" className="space-y-2 rounded-md border border-gray-200 p-2 text-sm dark:border-gray-700">
          {copyJob && <UFCProcessingJob job={copyJob} />}
          {plex.data?.[job.event_id]?.action && <div className="flex flex-wrap items-center gap-2">
            <UFCPlexStatus eventID={job.event_id} status={plex.data[job.event_id]} controls badges={false} />
          </div>}
          <div className="text-xs text-gray-500 dark:text-gray-400"><p>{job.source} ? Category: {job.category || "SABnzbd default"} ? Updated: {new Date(job.updated_at).toLocaleString()}</p><p>{job.remote_id ? `SAB ID: ${job.remote_id}` : "Awaiting confirmed SAB ID"} ? Release #{job.release_id}</p></div>
        </section>}
        {processingJobs.error && <p role="alert">Could not read processing jobs. {processingJobs.error.message}</p>}
        {previewID === job.id && preview.error && <p role="alert">Could not preview this download. {preview.error.message.includes("SAB completed storage is unavailable") ? "The completed source is no longer available. It may have been cleaned up or its drive may be offline." : preview.error.message}</p>}
        {previewID === job.id && preview.data && <section aria-label="Processing Preview" className="space-y-2 rounded-md border border-gray-300 p-3 text-sm dark:border-gray-700"><p className="font-medium">{preview.data.event_title} · {preview.data.status === "ready" ? "Ready to Copy" : "Needs Review"}</p><p className="break-all text-gray-500 dark:text-gray-400">Library root: {preview.data.destination_root}</p>{preview.data.reasons.map(reason => <p key={reason} className="text-amber-700 dark:text-amber-300">{reason}</p>)}<ul className="space-y-2">{preview.data.files.map((file, index) => <li key={`${file.source}-${index}`} className="rounded-md bg-gray-100 p-2 dark:bg-gray-750"><p className="break-all">{file.source} → {file.destination}</p><p className="text-gray-500 dark:text-gray-400">{componentNames([file.component])} · {file.state}</p>{file.reasons.map(reason => <p key={reason} className="text-amber-700 dark:text-amber-300">{reason}</p>)}</li>)}</ul><p className="text-gray-500 dark:text-gray-400">Existing Library files are never replaced. Optional source cleanup occurs only after complete verification.</p>{preview.data.files.length > 0 && preview.data.files.length <= 8 && (preview.data.status === "ready" || preview.data.files.length === 1 && preview.data.reasons.every(reason => reason === "Existing library files for this event need folder review") && preview.data.files[0].reasons.length === 1 && preview.data.files[0].reasons[0] === "Destination exists or contains an unsafe path; content is not verified") && !processingJobs.data?.some(copyJob => copyJob.acquisition_id === job.id) && <button type="button" onClick={() => { copy.reset(); setCopyConfirmationID(job.id); }} className={compactButton}>{preview.data.status === "ready" ? "Copy to Library" : "Review Conflict"}</button>}{copyConfirmationID === job.id && <div role="alert" className="space-y-2 rounded-md border border-blue-300 p-3 dark:border-blue-700"><p>{preview.data.status === "ready" ? "Copy the clearly matched media files into the proposed Library paths?" : "Create a review job for this existing destination? No copy starts until you choose keep both."} Optional cleanup happens only after complete verification.</p><button type="button" disabled={copy.isPending} onClick={() => copy.mutate(job.id)} className={`${compactButton} mr-3`}>{copy.isPending ? "Queuing…" : "Confirm"}</button><button type="button" disabled={copy.isPending} onClick={() => setCopyConfirmationID(undefined)}>Cancel</button></div>}{copyConfirmationID === job.id && copy.error && <p role="alert">Could not queue copy. {copy.error.message}</p>}</section>}
        {job.state !== "completed" && <progress value={job.percent} max={100} aria-label={`Progress for ${job.title}`} className="h-2 w-full" />}
        <UFCDownloadRecovery job={job} />
        {job.message && job.message !== "SABnzbd reports completion" && <p className="text-sm text-gray-600 dark:text-gray-400">{job.message}</p>}
      </article>})}
    </div>
  </Section></section>;
}
