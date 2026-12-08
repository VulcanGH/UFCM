// Copyright (c) 2026, UFC Manager contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package database

import (
	"context"
	"time"

	"github.com/autobrr/autobrr/internal/ufc/processing"
)

const plexFileQuery = `SELECT j.id,f.source_path,j.destination_root,f.destination_path,
	COALESCE(NULLIF(f.component,''),j.component),f.source_size,j.event_id,
	f.plex_state,f.plex_target,f.plex_checks
	FROM ufc_processing_files f JOIN ufc_processing_jobs j ON j.id=f.job_id
	JOIN ufc_library_roots r ON r.path=j.destination_root AND r.enabled=TRUE AND r.state='available'
	WHERE f.state='verified'`

func (r *Repository) PlexFiles(ctx context.Context, eventID string) ([]processing.PlexFile, error) {
	return r.readPlexFiles(ctx, plexFileQuery+` AND ($1='' OR j.event_id=$1)
		AND (j.state='completed' OR COALESCE(NULLIF(f.component,''),j.component)<>'main_card')
		ORDER BY j.updated_at DESC,j.id,f.source_path`, eventID)
}

func (r *Repository) DuePlexFiles(ctx context.Context, now time.Time) ([]processing.PlexFile, error) {
	return r.readPlexFiles(ctx, plexFileQuery+` AND j.state='completed' AND f.plex_due<>'' AND f.plex_due<=$1
		ORDER BY f.plex_due,j.id,f.source_path LIMIT 8`, now.UTC().Format(placeholderTimeFormat))
}

func (r *Repository) readPlexFiles(ctx context.Context, query string, arg string) ([]processing.PlexFile, error) {
	rows, err := r.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []processing.PlexFile
	for rows.Next() {
		var f processing.PlexFile
		if err := rows.Scan(&f.JobID, &f.Source, &f.Root, &f.Destination, &f.Component, &f.Size,
			&f.EventID, &f.State, &f.Target, &f.Checks); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func (r *Repository) SetPlexState(ctx context.Context, file processing.PlexFile, state, target string, next time.Time, checks int) (bool, error) {
	due := ""
	if !next.IsZero() {
		due = next.UTC().Format(placeholderTimeFormat)
	}
	result, err := r.db.ExecContext(ctx, `UPDATE ufc_processing_files
		SET plex_state=$1,plex_target=$2,plex_due=$3,plex_checks=$4
		WHERE job_id=$5 AND source_path=$6 AND state='verified'
		AND plex_state=$7 AND plex_target=$8 AND plex_checks=$9`,
		state, target, due, checks, file.JobID, file.Source, file.State, file.Target, file.Checks)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
