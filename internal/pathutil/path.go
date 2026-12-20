package pathutil

import (
	"net/url"
	"path"
	"path/filepath"
	"strings"
)

func withoutExtendedPrefix(pathname string) string {
	if !strings.HasPrefix(pathname, "\\\\?\\") && !strings.HasPrefix(pathname, "//?/") {
		return pathname
	}
	rest := pathname[4:]
	if len(rest) >= 4 && strings.EqualFold(strings.ReplaceAll(rest[:4], "/", `\`), `UNC\`) {
		rest = `\\` + rest[4:]
	}
	if ordinaryWindows(rest) {
		return rest
	}
	return pathname
}

func Windows(pathname string) bool { return ordinaryWindows(withoutExtendedPrefix(pathname)) }

func ordinaryWindows(pathname string) bool {
	if len(pathname) >= 3 && pathname[1] == ':' && ((pathname[0] >= 'A' && pathname[0] <= 'Z') || (pathname[0] >= 'a' && pathname[0] <= 'z')) && (pathname[2] == '/' || pathname[2] == '\\') {
		return true
	}
	if !strings.HasPrefix(pathname, `\\`) {
		return false
	}
	parts := strings.SplitN(strings.ReplaceAll(pathname[2:], `\`, "/"), "/", 3)
	return len(parts) >= 2 && parts[0] != "" && parts[1] != "" && parts[0] != "." && parts[0] != "?"
}

func IsAbs(pathname string) bool { return path.IsAbs(pathname) || Windows(pathname) }

func Clean(pathname string) string {
	pathname = withoutExtendedPrefix(pathname)
	if !Windows(pathname) {
		return path.Clean(pathname)
	}
	root, rest := windowsRoot(pathname)
	return strings.TrimSuffix(root, "/") + path.Clean("/"+rest)
}

func windowsRoot(pathname string) (string, string) {
	if strings.HasPrefix(pathname, `\\`) {
		parts := strings.SplitN(strings.ReplaceAll(pathname[2:], `\`, "/"), "/", 3)
		root := `\\` + parts[0] + `\` + parts[1] + "/"
		if len(parts) == 3 {
			return root, parts[2]
		}
		return root, ""
	}
	return strings.ToUpper(pathname[:1]) + ":/", strings.ReplaceAll(pathname[3:], `\`, "/")
}

func Key(pathname string) string {
	pathname = Clean(pathname)
	if Windows(pathname) {
		return strings.ToLower(pathname)
	}
	return pathname
}

func Same(a, b string) bool { return Key(a) == Key(b) }

func Under(base, cwd string) bool {
	if !IsAbs(base) || !IsAbs(cwd) || Windows(base) != Windows(cwd) {
		return false
	}
	base, cwd = Key(base), Key(cwd)
	return base == cwd || strings.HasPrefix(cwd, strings.TrimSuffix(base, "/")+"/")
}

func Dir(pathname string) string {
	pathname = Clean(pathname)
	if !Windows(pathname) {
		return path.Dir(pathname)
	}
	root, rest := windowsRoot(pathname)
	if rest == "" {
		return pathname
	}
	return strings.TrimSuffix(root, "/") + path.Dir("/"+rest)
}

func Join(base, relative string) string {
	if !Windows(base) {
		return path.Join(base, relative)
	}
	root, rest := windowsRoot(Clean(base))
	return strings.TrimSuffix(root, "/") + path.Join("/", rest, strings.ReplaceAll(relative, `\`, "/"))
}

func FileURI(pathname string) url.URL {
	if Windows(pathname) {
		pathname = Clean(pathname)
		if strings.HasPrefix(pathname, `\\`) {
			pathname = "//" + strings.Replace(pathname[2:], `\`, "/", 1)
		}
	} else {
		pathname = filepath.ToSlash(pathname)
	}
	if !strings.HasPrefix(pathname, "/") {
		pathname = "/" + pathname
	}
	return url.URL{Scheme: "file", Path: pathname}
}

func FromFileURI(u *url.URL) string {
	if u.Scheme != "file" {
		return ""
	}
	if u.Host != "" && u.Host != "localhost" {
		pathname := `\\` + u.Host + u.Path
		if Windows(pathname) {
			return Clean(pathname)
		}
		return ""
	}
	pathname := u.Path
	if len(pathname) >= 4 && pathname[0] == '/' && Windows(pathname[1:]) {
		pathname = pathname[1:]
	}
	if !IsAbs(pathname) {
		return ""
	}
	return Clean(pathname)
}
