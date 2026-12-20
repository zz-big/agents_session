package repoid

import (
	"net/url"
	"strings"

	"asx/internal/pathutil"
)

func Canonical(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || pathutil.Windows(raw) {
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

func Redact(raw string) string {
	if !strings.Contains(raw, "://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return u.String()
}

func Filter(input string) string {
	if id, ok := Canonical(input); ok {
		return id
	}
	id := strings.ToLower(strings.Trim(strings.TrimSpace(input), "/"))
	return strings.Trim(strings.TrimSuffix(id, ".git"), "/")
}
