// Copyright (c) 2026, UFC Manager contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package processing

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/autobrr/autobrr/internal/maintenance"
	"github.com/autobrr/autobrr/internal/ufc/catalogue"
	"github.com/autobrr/autobrr/internal/ufc/plexplaceholder"
	"github.com/autobrr/autobrr/pkg/errors"
	"github.com/rs/zerolog/log"
)

// PlexFile records the verified file associated with a Plex handoff.
type PlexFile struct {
	PlaceholderTask
	EventID, State, Target string
	Checks                 int
}

// PlexStatus describes a verified event's dummy and Plex handoff.
type PlexStatus struct {
	DummyPresent bool   `json:"dummy_present"`
	State        string `json:"state,omitempty"`
	Action       string `json:"action,omitempty"`
}

func ownedDummy(root, folder string) bool {
	folderPath, ok := jobPath(Job{DestinationRoot: root}, folder)
	if !ok {
		return false
	}
	name := folder + plexplaceholder.Suffix
	if info, err := os.Lstat(filepath.Join(folderPath, name)); err != nil || !info.Mode().IsRegular() {
		return false
	}
	for _, name := range []string{root, folderPath} {
		info, err := os.Lstat(name)
		if err != nil || !info.IsDir() || cleanupLinked(name, info) {
			return false
		}
	}
	event, err := os.OpenRoot(folderPath)
	if err != nil {
		return false
	}
	defer event.Close()
	visible, err := event.Lstat(name)
	if err != nil || !visible.Mode().IsRegular() {
		return false
	}
	owner, err := verifiedPlaceholderOwner(event)
	return err == nil && os.SameFile(visible, owner)
}

func (f PlexFile) readyForPlex() bool {
	if f.Component != "main_card" {
		return false
	}
	event, name, err := openPlaceholderEvent(f.PlaceholderTask)
	if err != nil {
		return false
	}
	defer event.Close()
	_, visibleErr := event.Lstat(name)
	_, ownerErr := event.Lstat(placeholderOwner)
	return os.IsNotExist(visibleErr) && os.IsNotExist(ownerErr)
}

func (s *Service) selectPlexFile(files []PlexFile) (PlexFile, bool) {
	var selected PlexFile
	for _, file := range files {
		if s.plex == nil || file.Component != "main_card" || !s.plex.mapsRoot(file.Root) {
			continue
		}
		if selected.JobID == "" {
			selected = file
		}
		if file.State != "" && file.State != "done" {
			return file, true
		}
	}
	return selected, selected.JobID != ""
}

// PlexStatuses reads event status without contacting Plex.
func (s *Service) PlexStatuses(ctx context.Context) (map[string]PlexStatus, error) {
	files, err := s.repo.PlexFiles(ctx, "")
	if err != nil {
		return nil, err
	}
	byEvent := map[string][]PlexFile{}
	for _, file := range files {
		byEvent[file.EventID] = append(byEvent[file.EventID], file)
	}
	statuses := make(map[string]PlexStatus)
	folders := map[string]bool{}
	for id, candidates := range byEvent {
		var status PlexStatus
		for _, file := range candidates {
			folder, _, ok := strings.Cut(file.Destination, "/")
			if !ok {
				continue
			}
			key := filepath.Join(file.Root, folder)
			present, checked := folders[key]
			if !checked {
				present = ownedDummy(file.Root, folder)
				folders[key] = present
			}
			status.DummyPresent = status.DummyPresent || present
		}
		if file, ok := s.selectPlexFile(candidates); ok {
			status.State = file.State
			switch file.State {
			case "", "scan_review", "trash_review":
				if !status.DummyPresent && file.readyForPlex() {
					status.Action = "scan"
				}
			case "trash_ready":
				if file.Target == s.plex.target && !status.DummyPresent {
					status.Action = "trash"
				} else {
					status.State, status.Action = "scan_review", "scan"
				}
			}
		}
		if status.State == "done" {
			status.State = ""
		}
		if status != (PlexStatus{}) {
			statuses[id] = status
		}
	}
	return statuses, nil
}

// QueuePlexAction schedules a scan or a guarded section trash purge.
func (s *Service) QueuePlexAction(ctx context.Context, eventID, action string) error {
	ctx, release, ok := maintenance.Application.EnterContext(ctx)
	if !ok {
		return errors.Wrap(catalogue.ErrInvalidEdit, "Plex updates are paused during maintenance")
	}
	defer release()
	if s.plex == nil {
		return errors.Wrap(catalogue.ErrInvalidEdit, "configure the Plex connection first")
	}
	files, err := s.repo.PlexFiles(ctx, eventID)
	if err != nil {
		return err
	}
	file, found := s.selectPlexFile(files)
	if eventID == "" || !found || !file.readyForPlex() {
		return errors.Wrap(catalogue.ErrInvalidEdit, "the verified main card must be present and its dummy removed")
	}
	var state string
	switch {
	case action == "scan" && (file.State == "" || file.State == "scan_review" || file.State == "trash_review" ||
		file.State == "trash_ready" && file.Target != s.plex.target):
		state = "scan_requested"
	case action == "trash" && file.State == "trash_ready" && file.Target == s.plex.target:
		state = "trash_pending"
	default:
		return errors.Wrap(catalogue.ErrInvalidEdit, "this Plex action is unavailable for the event")
	}
	saved, err := s.repo.SetPlexState(ctx, file, state, s.plex.target, time.Now(), 0)
	if err == nil && !saved {
		return errors.Wrap(catalogue.ErrInvalidEdit, "the Plex status changed, refresh and try again")
	}
	return err
}

func (s *Service) reconcilePlex(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		workCtx, release, allowed := maintenance.Application.EnterContext(ctx)
		if allowed {
			files, err := s.repo.DuePlexFiles(workCtx, time.Now())
			if err == nil {
				for _, file := range files {
					if workCtx.Err() != nil {
						break
					}
					s.processPlexFile(workCtx, file)
				}
			}
			release()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) processPlexFile(ctx context.Context, file PlexFile) {
	now := time.Now()
	advance := func(state string, delay time.Duration, checks int) bool {
		var next time.Time
		if delay >= 0 {
			next = now.Add(delay)
		}
		ok, err := s.repo.SetPlexState(ctx, file, state, file.Target, next, checks)
		if err != nil && ctx.Err() == nil {
			log.Warn().Err(err).Str("job_id", file.JobID).Msg("Plex handoff progress could not be saved")
		}
		return ok
	}
	purging := file.State == "purging"
	purge := file.State == "trash_pending"
	review := "scan_review"
	if purge || purging {
		review = "trash_review"
	}
	if s.plex == nil || file.Target != s.plex.target || !s.plex.mapsRoot(file.Root) || !file.readyForPlex() {
		advance(review, -1, 0)
		return
	}
	folder, _, _ := strings.Cut(file.Destination, "/")
	stepCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := s.runPlexStep(stepCtx, file, folder, advance, purge, purging)
	if err != nil && ctx.Err() == nil {
		log.Warn().Err(err).Str("job_id", file.JobID).Msg("Plex handoff needs review")
		advance(review, -1, 0)
	}
}

func (s *Service) runPlexStep(ctx context.Context, file PlexFile, folder string, advance func(string, time.Duration, int) bool, purge, purging bool) error {
	p := s.plex
	idle, err := p.sectionReady(ctx, purge)
	if err != nil {
		return err
	}
	start := file.State == "scan_pending" || file.State == "scan_requested"
	wait := func() error {
		if file.Checks >= 24 {
			return fmt.Errorf("Plex did not confirm the main card and dummy state in time")
		}
		advance(file.State, 5*time.Second, file.Checks+1)
		return nil
	}
	if !idle {
		return wait()
	}
	busy, err := p.scanning(ctx)
	if err != nil {
		return err
	}
	if busy {
		return wait()
	}
	if start {
		if err := p.scan(ctx, folder); err != nil {
			return err
		}
		state := "scanning_manual"
		if file.State == "scan_pending" {
			state = "scanning"
		}
		advance(state, 5*time.Second, 0)
		return nil
	}
	main := p.plexRoot + "/" + file.Destination
	dummy := p.plexRoot + "/" + folder + "/" + folder + plexplaceholder.Suffix
	videos, err := p.movies(ctx, false)
	if err != nil {
		return err
	}
	inventory := p.inventory(videos, main, dummy, purge)
	if inventory.mainFound && !inventory.dummyFound {
		trash, err := p.movies(ctx, true)
		if err != nil {
			return err
		}
		if p.inventory(trash, main, dummy, false).dummyFound {
			return wait()
		}
		advance("done", -1, 0)
		return nil
	}
	if inventory.mainFound && inventory.dummyFound && !inventory.dummyUnavailable && inventory.dummyID != "-" {
		movie, err := p.movie(ctx, inventory.dummyID)
		if err != nil {
			return err
		}
		detail := p.inventory([]plexVideo{movie}, main, dummy, purge)
		inventory.dummyUnavailable = detail.dummyUnavailable
		inventory.otherUnavailable = inventory.otherUnavailable || detail.otherUnavailable
	}
	if !inventory.mainFound || !inventory.dummyUnavailable || purging {
		return wait()
	}
	if !purge {
		if file.State == "scanning" && p.autoTrash {
			advance("trash_pending", 0, 0)
		} else {
			advance("trash_ready", -1, 0)
		}
		return nil
	}
	if inventory.otherUnavailable {
		return fmt.Errorf("Plex library contains other unavailable or unverified media")
	}
	trash, err := p.movies(ctx, true)
	if err != nil {
		return err
	}
	for _, video := range trash {
		item := p.inventory([]plexVideo{video}, main, dummy, true)
		if !item.dummyUnavailable || item.otherUnavailable {
			return fmt.Errorf("Plex library trash contains other media")
		}
	}
	idle, err = p.sectionReady(ctx, true)
	if err != nil {
		return err
	}
	busy, err = p.scanning(ctx)
	if err != nil {
		return err
	}
	if !idle || busy {
		return wait()
	}
	if !file.readyForPlex() {
		return fmt.Errorf("the main card or dummy changed during the Plex check")
	}
	// An interrupted request is reconciled by observing Plex. It is never replayed.
	if advance("purging", 15*time.Second, 0) {
		if err := p.request(ctx, http.MethodPut, p.sectionPath()+"/emptyTrash", nil, nil, -1); err != nil {
			log.Warn().Err(err).Str("job_id", file.JobID).Msg("Plex trash purge outcome needs verification")
		}
	}
	return nil
}
