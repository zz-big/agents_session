// Package repoid derives a stable repository identifier from a remote URL,
// so the same repository matches across URL spellings for filtering and,
// later, repository-based permissions. It depends on nothing in this module.
//
// The identifier is "host/path": lowercase, without scheme, user info, port
// or ".git". SSH host aliases (a Host entry in ~/.ssh/config)
// are kept as written: resolving them needs local configuration, and a server
// must verify repository identity itself rather than trust this value.
package repoid

import (
	"net/url"
	"strings"
)

// Canonical returns the identifier for raw, or false for empty input, local
// paths and anything that does not name a host and a path.
func Canonical(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	var host, path string
	if i := strings.Index(raw, "://"); i >= 0 {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" {
			return "", false
		}
		host, path = u.Hostname(), u.Path
	} else if at, colon := strings.Index(raw, "@"), strings.Index(raw, ":"); colon > 0 && (at < 0 || at < colon) && !strings.HasPrefix(raw, "/") {
		// scp-like syntax: [user@]host:path
		host, path = raw[at+1:colon], raw[colon+1:]
	} else {
		return "", false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	path = strings.ToLower(strings.Trim(path, "/"))
	path = strings.TrimSuffix(path, ".git")
	path = strings.Trim(path, "/")
	if host == "" || path == "" {
		return "", false
	}
	return host + "/" + path, true
}
