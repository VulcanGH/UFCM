// Copyright (c) 2026, UFC Manager contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package processing

import (
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type plexClient struct {
	server, token, section, localRoot, plexRoot, target string
	autoTrash                                           bool
	http                                                *http.Client
}

type plexHTTPError int

func (status plexHTTPError) Error() string {
	return fmt.Sprintf("Plex returned HTTP %d", status)
}

func loadPlexClient() *plexClient {
	address := strings.TrimSpace(os.Getenv("UFCM_PLEX_URL"))
	section, sectionErr := strconv.Atoi(os.Getenv("UFCM_PLEX_SECTION"))
	localRoot := filepath.Clean(os.Getenv("UFCM_PLEX_LOCAL_ROOT"))
	plexRoot := strings.TrimRight(strings.ReplaceAll(os.Getenv("UFCM_PLEX_ROOT"), "\\", "/"), "/")
	if sectionErr != nil || section <= 0 || !filepath.IsAbs(localRoot) || !absolutePlexPath(plexRoot) {
		return nil
	}
	client := loadPlexConnection(address)
	if client == nil {
		return nil
	}
	client.section, client.localRoot, client.plexRoot = strconv.Itoa(section), localRoot, plexRoot
	target := sha256.Sum256([]byte(strings.Join([]string{client.server, client.section, localRoot, plexRoot}, "\x00")))
	client.target = fmt.Sprintf("%x", target)
	client.autoTrash = os.Getenv("UFCM_PLEX_AUTO_TRASH") == "true"
	return client
}

func loadPlexConnection(address string) *plexClient {
	server, err := url.Parse(address)
	if err != nil || server.Host == "" || server.User != nil ||
		server.Scheme != "http" && server.Scheme != "https" ||
		strings.Trim(server.Path, "/") != "" || server.RawQuery != "" || server.Fragment != "" {
		return nil
	}
	token := resolvePlexToken(server.Hostname(), os.Getenv("UFCM_PLEX_TOKEN"), localPlexToken)
	if token == "" {
		return nil
	}
	return &plexClient{
		server: server.Scheme + "://" + server.Host,
		token:  token,
		http: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func resolvePlexToken(host, configured string, readLocal func() string) string {
	if token := strings.TrimSpace(configured); token != "" {
		return token
	}
	if strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback() {
		return strings.TrimSpace(readLocal())
	}
	return ""
}

func absolutePlexPath(p string) bool {
	return strings.HasPrefix(p, "/") || len(p) > 2 && p[1:3] == ":/"
}

func (p *plexClient) mapsRoot(root string) bool {
	return sameCleanupPath(root, p.localRoot)
}

func (p *plexClient) sectionPath() string {
	return "/library/sections/" + p.section
}

func (p *plexClient) request(ctx context.Context, method, endpoint string, query url.Values, out any, offset int) error {
	address := p.server + endpoint
	if len(query) != 0 {
		address += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return fmt.Errorf("could not form Plex request")
	}
	if p.token != "" {
		req.Header.Set("X-Plex-Token", p.token)
	}
	req.Header.Set("X-Plex-Client-Identifier", "ufcm")
	req.Header.Set("Accept", "application/xml")
	if offset >= 0 {
		req.Header.Set("X-Plex-Container-Start", strconv.Itoa(offset))
		req.Header.Set("X-Plex-Container-Size", "200")
	}
	res, err := p.http.Do(req)
	if err != nil {
		return fmt.Errorf("Plex did not respond")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return plexHTTPError(res.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out); err != nil {
		return fmt.Errorf("Plex returned an incomplete response")
	}
	return nil
}

// PlexConnection is the result of a read-only Plex authentication check.
type PlexConnection struct {
	Connected bool   `json:"connected"`
	Message   string `json:"message"`
}

// PlexConnection checks the credentials without starting a scan or changing Plex.
func (s *Service) PlexConnection(ctx context.Context) PlexConnection {
	client := s.plex
	if client == nil {
		address := strings.TrimSpace(os.Getenv("UFCM_PLEX_URL"))
		if address == "" {
			address = "http://127.0.0.1:32400"
		}
		client = loadPlexConnection(address)
	}
	if client == nil {
		return PlexConnection{Message: "Check the Plex server URL and the token available to UFCM."}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var sections struct {
		XMLName xml.Name `xml:"MediaContainer"`
	}
	err := client.request(ctx, http.MethodGet, "/library/sections", nil, &sections, -1)
	if plexAuthDenied(err) {
		return PlexConnection{Message: "Plex rejected the token. Check the token or the Windows account running UFCM."}
	}
	if err != nil {
		return PlexConnection{Message: "Could not verify the Plex server. Check that Plex is running and reachable."}
	}
	anonymous := *client
	anonymous.token = ""
	err = anonymous.request(ctx, http.MethodGet, "/library/sections", nil, nil, -1)
	if plexAuthDenied(err) {
		return PlexConnection{Connected: true, Message: "Plex accepted the token."}
	}
	if err == nil {
		return PlexConnection{Message: "Plex allows access without a token from this address, so UFCM could not verify it."}
	}
	return PlexConnection{Message: "UFCM could not verify that Plex requires the token."}
}

func plexAuthDenied(err error) bool {
	var status plexHTTPError
	return errors.As(err, &status) && (status == http.StatusUnauthorized || status == http.StatusForbidden)
}

func (p *plexClient) scan(ctx context.Context, folder string) error {
	folderPath := p.plexRoot + "/" + folder
	if len(p.plexRoot) > 2 && p.plexRoot[1] == ':' || strings.HasPrefix(p.plexRoot, "//") {
		folderPath = strings.ReplaceAll(folderPath, "/", "\\")
	}
	query := url.Values{"path": {folderPath}}
	endpoint := p.sectionPath() + "/refresh"
	err := p.request(ctx, http.MethodPost, endpoint, query, nil, -1)
	var status plexHTTPError
	if errors.As(err, &status) && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
		return p.request(ctx, http.MethodGet, endpoint, query, nil, -1)
	}
	return err
}

func plexPathEqual(a, b string) bool {
	a = strings.ReplaceAll(a, "\\", "/")
	b = strings.ReplaceAll(b, "\\", "/")
	if len(b) > 2 && b[1] == ':' || strings.HasPrefix(b, "//") {
		return strings.EqualFold(path.Clean(a), path.Clean(b))
	}
	return path.Clean(a) == path.Clean(b)
}

func (p *plexClient) sectionReady(ctx context.Context, purge bool) (bool, error) {
	var sections struct {
		XMLName     xml.Name `xml:"MediaContainer"`
		Directories []struct {
			Key        string `xml:"key,attr"`
			Type       string `xml:"type,attr"`
			Refreshing string `xml:"refreshing,attr"`
			Locations  []struct {
				Path string `xml:"path,attr"`
			} `xml:"Location"`
		} `xml:"Directory"`
	}
	if err := p.request(ctx, http.MethodGet, "/library/sections", nil, &sections, -1); err != nil {
		return false, err
	}
	for _, section := range sections.Directories {
		if section.Key != p.section || section.Type != "movie" {
			continue
		}
		if purge && len(section.Locations) != 1 {
			break
		}
		for _, location := range section.Locations {
			if plexPathEqual(location.Path, p.plexRoot) {
				return section.Refreshing != "1" && section.Refreshing != "true", nil
			}
		}
	}
	return false, fmt.Errorf("Plex movie library locations do not match the configured root")
}

func (p *plexClient) scanning(ctx context.Context) (bool, error) {
	var activities struct {
		XMLName xml.Name `xml:"MediaContainer"`
		Items   []struct {
			Type string `xml:"type,attr"`
		} `xml:"Activity"`
	}
	if err := p.request(ctx, http.MethodGet, "/activities", nil, &activities, -1); err != nil {
		return false, err
	}
	for _, item := range activities.Items {
		kind := strings.ToLower(item.Type)
		if kind == "" || strings.Contains(kind, "scan") || strings.HasPrefix(kind, "library.update") {
			return true, nil
		}
	}
	return false, nil
}

type plexPart struct {
	File       string `xml:"file,attr"`
	Deleted    string `xml:"deletedAt,attr"`
	Exists     string `xml:"exists,attr"`
	Accessible string `xml:"accessible,attr"`
}

type plexVideo struct {
	ID      string `xml:"ratingKey,attr"`
	Deleted string `xml:"deletedAt,attr"`
	Media   []struct {
		Deleted string     `xml:"deletedAt,attr"`
		Parts   []plexPart `xml:"Part"`
	} `xml:"Media"`
}

func (p *plexClient) movie(ctx context.Context, id string) (plexVideo, error) {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return plexVideo{}, fmt.Errorf("Plex returned an invalid movie ID")
	}
	var item struct {
		XMLName xml.Name    `xml:"MediaContainer"`
		Videos  []plexVideo `xml:"Video"`
	}
	query := url.Values{"checkFileAvailability": {"1"}}
	if err := p.request(ctx, http.MethodGet, "/library/metadata/"+id, query, &item, -1); err != nil {
		return plexVideo{}, err
	}
	if len(item.Videos) != 1 || item.Videos[0].ID != id {
		return plexVideo{}, fmt.Errorf("Plex did not return the expected movie")
	}
	return item.Videos[0], nil
}

func plexDeleted(value string) bool {
	return value != "" && value != "0"
}

func (p *plexClient) movies(ctx context.Context, trash bool) ([]plexVideo, error) {
	query := url.Values{"includeMedia": {"1"}, "includeCollections": {"0"}, "includeExternalMedia": {"0"}}
	if trash {
		query.Set("trash", "1")
	}
	var videos []plexVideo
	seen := map[string]bool{}
	var total int
	for {
		var page struct {
			XMLName xml.Name    `xml:"MediaContainer"`
			Size    *int        `xml:"size,attr"`
			Total   *int        `xml:"totalSize,attr"`
			Offset  *int        `xml:"offset,attr"`
			Videos  []plexVideo `xml:"Video"`
		}
		offset := len(videos)
		if err := p.request(ctx, http.MethodGet, p.sectionPath()+"/all", query, &page, offset); err != nil {
			return nil, err
		}
		if page.Size == nil || *page.Size != len(page.Videos) ||
			page.Offset != nil && *page.Offset != offset ||
			offset > 0 && (page.Total == nil || *page.Total != total) {
			return nil, fmt.Errorf("Plex movie inventory changed or was incomplete")
		}
		if offset == 0 {
			if page.Total == nil {
				return nil, fmt.Errorf("Plex did not report a complete movie inventory")
			}
			total = *page.Total
			if total < 0 || total > 20000 {
				return nil, fmt.Errorf("Plex movie inventory is outside the supported size")
			}
		}
		for _, item := range page.Videos {
			if item.ID == "" || seen[item.ID] || len(item.Media) == 0 {
				return nil, fmt.Errorf("Plex movie inventory is missing media details")
			}
			seen[item.ID] = true
		}
		videos = append(videos, page.Videos...)
		if len(videos) == total {
			return videos, nil
		}
		if len(videos) > total || len(page.Videos) == 0 {
			return nil, fmt.Errorf("Plex movie inventory changed or was incomplete")
		}
	}
}

type plexInventory struct {
	mainFound, dummyFound, dummyUnavailable, otherUnavailable bool
	dummyID                                                   string
}

func (p *plexClient) inventory(videos []plexVideo, main, dummy string, checkLocal bool) plexInventory {
	var result plexInventory
	root := strings.TrimRight(p.plexRoot, "/")
	for _, video := range videos {
		for _, media := range video.Media {
			if len(media.Parts) == 0 {
				result.otherUnavailable = true
			}
			for _, part := range media.Parts {
				unavailable := plexDeleted(video.Deleted) || plexDeleted(media.Deleted) ||
					plexDeleted(part.Deleted) || part.Exists == "0" || part.Exists == "false" ||
					part.Accessible == "0" || part.Accessible == "false"
				switch {
				case plexPathEqual(part.File, dummy):
					result.dummyUnavailable = unavailable && !result.dummyFound
					result.dummyFound = true
					if result.dummyID == "" {
						result.dummyID = video.ID
					} else {
						result.dummyID = "-"
					}
				case plexPathEqual(part.File, main) && !unavailable:
					result.mainFound = true
				default:
					if unavailable || checkLocal && !p.availablePart(root, part.File) {
						result.otherUnavailable = true
					}
				}
			}
		}
	}
	return result
}

func (p *plexClient) availablePart(root, file string) bool {
	file = strings.ReplaceAll(file, "\\", "/")
	if len(file) <= len(root)+1 || file[len(root)] != '/' || !plexPathEqual(file[:len(root)], root) {
		return false
	}
	relative := file[len(root)+1:]
	return safeExistingFile(p.localRoot, relative)
}
