// Copyright (c) 2026, UFC Manager contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package processing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/autobrr/autobrr/internal/ufc/plexplaceholder"
	"github.com/stretchr/testify/require"
)

type plexTestRepository struct {
	repository
	file PlexFile
}

func TestResolvePlexToken(t *testing.T) {
	for _, tt := range []struct {
		name, host, configured, expected string
		localRead                        bool
	}{
		{name: "explicit override", host: "localhost", configured: " manual ", expected: "manual"},
		{name: "localhost", host: "LOCALHOST", expected: "registry", localRead: true},
		{name: "IPv4 loopback", host: "127.0.0.1", expected: "registry", localRead: true},
		{name: "IPv6 loopback", host: "::1", expected: "registry", localRead: true},
		{name: "remote token", host: "plex.example.test", configured: "manual", expected: "manual"},
		{name: "remote without token", host: "plex.example.test"},
		{name: "LAN without token", host: "192.168.0.10"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			read := false
			token := resolvePlexToken(tt.host, tt.configured, func() string {
				read = true
				return " registry "
			})
			require.Equal(t, tt.localRead, read)
			require.Equal(t, tt.expected, token)
		})
	}
}

func TestPlexConnection(t *testing.T) {
	for _, tt := range []struct {
		name                 string
		withToken, anonymous int
		response, message    string
		connected            bool
	}{
		{name: "authenticated", withToken: 200, anonymous: 401, response: "<MediaContainer/>", connected: true, message: "Plex accepted"},
		{name: "rejected token", withToken: 401, message: "Plex rejected"},
		{name: "anonymous access", withToken: 200, anonymous: 200, response: "<MediaContainer/>", message: "Plex allows access without a token"},
		{name: "wrong server", withToken: 200, response: "<html/>", message: "Could not verify"},
		{name: "server unavailable", withToken: 503, message: "Could not verify"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/library/sections" {
					t.Errorf("unexpected Plex request: %s %s", r.Method, r.URL)
				}
				switch r.Header.Get("X-Plex-Token") {
				case "fixture":
					w.WriteHeader(tt.withToken)
					fmt.Fprint(w, tt.response)
				case "":
					if tt.anonymous == 0 {
						t.Error("unexpected anonymous Plex request")
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					w.WriteHeader(tt.anonymous)
				default:
					t.Error("unexpected Plex token")
					w.WriteHeader(http.StatusUnauthorized)
				}
			}))
			defer server.Close()
			t.Setenv("UFCM_PLEX_URL", server.URL)
			t.Setenv("UFCM_PLEX_TOKEN", "fixture")
			result := (&Service{}).PlexConnection(t.Context())
			require.Equal(t, tt.connected, result.Connected)
			require.Contains(t, result.Message, tt.message)
		})
	}
}

func (r *plexTestRepository) PlexFiles(context.Context, string) ([]PlexFile, error) {
	return []PlexFile{r.file}, nil
}

func (r *plexTestRepository) SetPlexState(_ context.Context, file PlexFile, state, target string, _ time.Time, checks int) (bool, error) {
	if file != r.file {
		return false, nil
	}
	r.file.State, r.file.Target, r.file.Checks = state, target, checks
	return true, nil
}

func TestPlexScanAndGuardedTrash(t *testing.T) {
	for _, scenario := range []struct {
		name                                 string
		auto, unrelated, incomplete, timeout bool
	}{
		{name: "manual"},
		{name: "automatic", auto: true},
		{name: "unrelated unavailable item", unrelated: true},
		{name: "incomplete inventory", incomplete: true},
		{name: "uncertain purge", timeout: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			const folder = "UFC & Fixtures (2026)"
			const main = folder + "/Main.mp4"
			require.NoError(t, os.Mkdir(filepath.Join(root, folder), 0755))
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(main)), []byte("main"), 0600))

			var scans, purges atomic.Int32
			var scanning, mainIndexed, dummyUnavailable, dummyGone atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Plex-Token") != "fixture" || r.URL.Query().Has("X-Plex-Token") {
					t.Error("token must be sent in the header only")
				}
				switch r.URL.Path {
				case "/library/sections":
					fmt.Fprint(w, `<MediaContainer><Directory key="7" type="movie" refreshing="0"><Location path="/plex/media"/></Directory></MediaContainer>`)
				case "/activities":
					if scanning.Load() {
						fmt.Fprint(w, `<MediaContainer><Activity type="library.update.section"/></MediaContainer>`)
					} else {
						fmt.Fprint(w, `<MediaContainer/>`)
					}
				case "/library/sections/7/refresh":
					if r.Method != http.MethodPost || r.URL.Query().Get("path") != "/plex/media/"+folder {
						t.Errorf("unexpected scan request: %s %s", r.Method, r.URL)
					}
					scans.Add(1)
				case "/library/sections/7/all":
					var items []string
					if r.URL.Query().Get("trash") != "1" {
						var media string
						if mainIndexed.Load() {
							media += `<Media><Part file="/plex/media/UFC &amp; Fixtures (2026)/Main.mp4" exists="1"/></Media>`
						}
						if !dummyGone.Load() {
							var deleted string
							if dummyUnavailable.Load() {
								deleted = ` deletedAt="123"`
							}
							media += `<Media` + deleted + `><Part file="/plex/media/UFC &amp; Fixtures (2026)/UFC &amp; Fixtures (2026)` + plexplaceholder.Suffix + `"/></Media>`
						}
						items = append(items, `<Video ratingKey="1">`+media+`</Video>`)
					}
					if scenario.unrelated {
						items = append(items, `<Video ratingKey="2" deletedAt="234"><Media><Part file="/plex/media/Other/Main.mp4"/></Media></Video>`)
					}
					if scenario.incomplete && r.URL.Query().Get("trash") == "1" {
						fmt.Fprint(w, `<MediaContainer size="0"/>`)
						return
					}
					fmt.Fprintf(w, `<MediaContainer size="%d" totalSize="%d" offset="0">`, len(items), len(items))
					for _, item := range items {
						fmt.Fprint(w, item)
					}
					fmt.Fprint(w, `</MediaContainer>`)
				case "/library/sections/7/emptyTrash":
					if r.Method != http.MethodPut || scanning.Load() || !mainIndexed.Load() || !dummyUnavailable.Load() {
						t.Error("unexpected trash request")
					}
					purges.Add(1)
					if scenario.timeout {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					dummyGone.Store(true)
				default:
					t.Errorf("unexpected Plex path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			plex := &plexClient{server: server.URL, token: "fixture", section: "7", localRoot: root,
				plexRoot: "/plex/media", target: "saved-target", autoTrash: scenario.auto, http: server.Client()}
			repo := &plexTestRepository{file: PlexFile{
				PlaceholderTask: PlaceholderTask{JobID: "copy", Root: root, Destination: main, Size: 4, Component: "main_card"},
				EventID:         "event", State: "scan_pending", Target: plex.target,
			}}
			ctx := t.Context()
			tick := func() { (&Service{repo: repo, plex: plex}).processPlexFile(ctx, repo.file) }
			tick()
			require.Equal(t, "scanning", repo.file.State)
			require.EqualValues(t, 1, scans.Load())
			scanning.Store(true)
			tick()
			scanning.Store(false)
			tick()
			require.Zero(t, purges.Load())
			require.Equal(t, "scanning", repo.file.State)
			mainIndexed.Store(true)
			dummyUnavailable.Store(true)
			tick()
			if !scenario.auto {
				require.Equal(t, "trash_ready", repo.file.State)
				require.Zero(t, purges.Load())
				service := &Service{repo: repo, plex: plex}
				require.NoError(t, service.QueuePlexAction(ctx, "event", "trash"))
			}
			require.Equal(t, "trash_pending", repo.file.State)
			tick()
			if scenario.unrelated || scenario.incomplete {
				require.Zero(t, purges.Load())
				require.Equal(t, "trash_review", repo.file.State)
				return
			}
			require.Equal(t, "purging", repo.file.State)
			tick()
			require.EqualValues(t, 1, purges.Load())
			if scenario.timeout {
				require.Equal(t, "purging", repo.file.State)
			} else {
				require.Equal(t, "done", repo.file.State)
			}
			require.FileExists(t, filepath.Join(root, filepath.FromSlash(main)))
		})
	}
}
