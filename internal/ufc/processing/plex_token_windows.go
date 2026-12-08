// Copyright (c) 2026, UFC Manager contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package processing

import "golang.org/x/sys/windows/registry"

func localPlexToken() string {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Plex, Inc.\Plex Media Server`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()

	token, kind, err := key.GetStringValue("PlexOnlineToken")
	if err != nil || kind != registry.SZ {
		return ""
	}
	return token
}
