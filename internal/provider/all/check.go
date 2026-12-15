package all

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func Problems(d Deps, census map[model.Agent]*linefile.Census) []string {
	var out []string
	for _, p := range Providers(d) {
		if c := census[p.Info().Agent]; c != nil {
			out = append(out, problems(p.Info(), c)...)
		}
	}
	return out
}

func problems(info provider.Info, c *linefile.Census) []string {
	var out []string
	report := func(format string, args ...any) {
		out = append(out, string(info.Agent)+": "+fmt.Sprintf(format, args...))
	}
	if c.Sources == 0 {
		report("installed, but no session source was found; the agent may have moved its files")
		return out
	}
	for _, kind := range slices.Sorted(maps.Keys(c.Unknown)) {
		report("undeclared record kind or value %s (%d)", kind, c.Unknown[kind])
	}
	if c.Undecodable > 0 {
		report("%d records cannot be decoded", c.Undecodable)
	}
	if info.Verified == "" {
		return out
	}
	if len(c.Versions) == 0 {
		report("no version found in any source; the agent may have moved the version field")
		return out
	}
	newest := slices.MaxFunc(slices.Sorted(maps.Keys(c.Versions)), CompareVersions)
	if CompareVersions(newest, info.Verified) > 0 {
		report("version %s is newer than the verified %s; check the format, then raise Info.Verified and the agent doc", newest, info.Verified)
	}
	return out
}

var versionParts = regexp.MustCompile(`[0-9]+|[A-Za-z]+`)

func CompareVersions(a, b string) int {
	coreA, preA, isPreA := strings.Cut(a, "-")
	coreB, preB, isPreB := strings.Cut(b, "-")
	if c := compareParts(coreA, coreB); c != 0 {
		return c
	}
	if isPreA != isPreB {
		if isPreA {
			return -1
		}
		return 1
	}
	return compareParts(preA, preB)
}

func compareParts(a, b string) int {
	return slices.CompareFunc(versionParts.FindAllString(a, -1), versionParts.FindAllString(b, -1), func(x, y string) int {
		nx, errX := strconv.Atoi(x)
		ny, errY := strconv.Atoi(y)
		switch {
		case errX == nil && errY == nil:
			return cmp.Compare(nx, ny)
		case errX == nil:
			return -1
		case errY == nil:
			return 1
		}
		return strings.Compare(x, y)
	})
}
