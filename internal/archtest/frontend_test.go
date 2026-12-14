package archtest

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var frontendImport = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(?\s*)['"]([^'"]+)['"]`)

var frontendLayers = map[string][]string{
	"domain":     {"domain"},
	"lib":        {"lib"},
	"components": {"components", "domain", "lib"},
	"bridge":     {"bridge", "domain", "lib"},
	"features":   {"domain", "lib", "components"},
	"app":        {"app", "features", "bridge", "domain", "lib", "components"},
	"main":       {"app", "bridge", "components", "lib"},
}

func TestFrontendLayering(t *testing.T) {
	files := frontendSources(t, map[string]bool{".ts": true, ".tsx": true})
	for _, v := range frontendLayerViolations(files) {
		t.Error(v)
	}
}

func TestFrontendColorsComeFromTokens(t *testing.T) {
	files := frontendSources(t, map[string]bool{".css": true})
	for _, v := range frontendColorViolations(files) {
		t.Error(v)
	}
}

func frontendSources(t *testing.T, exts map[string]bool) map[string]string {
	t.Helper()
	root, err := filepath.Abs("../../frontend/src")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !exts[filepath.Ext(p)] {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = string(src)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no frontend sources found")
	}
	return files
}

func frontendModule(file string) (layer, module string) {
	parts := strings.Split(file, "/")
	switch {
	case len(parts) == 1 && (file == "main.tsx" || file == "assets.d.ts"):
		return "main", "main"
	case parts[0] == "features" && len(parts) >= 3:
		return "features", "features/" + parts[1]
	case len(parts) >= 2:
		if _, ok := frontendLayers[parts[0]]; ok && parts[0] != "main" && parts[0] != "features" {
			return parts[0], parts[0]
		}
	}
	return "", ""
}

func frontendLayerViolations(files map[string]string) []string {
	var out []string
	for _, file := range sortedKeys(files) {
		layer, module := frontendModule(file)
		if layer == "" {
			out = append(out, file+": not in a known frontend layer")
			continue
		}
		for _, m := range frontendImport.FindAllStringSubmatch(files[file], -1) {
			spec := m[1]
			if !strings.HasPrefix(spec, ".") {
				continue
			}
			target := path.Clean(path.Join(path.Dir(file), spec))
			if strings.HasPrefix(target, "..") {
				if layer != "lib" {
					out = append(out, file+": imports "+spec+" outside frontend/src")
				}
				continue
			}
			targetLayer, targetModule := frontendModule(target)
			if targetModule == module {
				continue
			}
			if !contains(frontendLayers[layer], targetLayer) || (layer == "features" && targetLayer == "features") {
				out = append(out, file+": "+module+" must not import "+target)
				continue
			}
			if targetLayer == "features" && path.Base(target) != "index.ts" {
				out = append(out, file+": imports "+target+" instead of the feature's index.ts")
			}
		}
	}
	sort.Strings(out)
	return out
}

var (
	cssBlock     = regexp.MustCompile(`\{([^{}]*)\}`)
	colorLiteral = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(?:light-dark|rgba?|hsla?|oklch|lab|lch|color-mix)\(`)
)

func frontendColorViolations(files map[string]string) []string {
	var out []string
	for _, file := range sortedKeys(files) {
		if file == "components/ui/tokens.css" {
			continue
		}
		seen := map[string]bool{}
		for _, block := range cssBlock.FindAllStringSubmatch(files[file], -1) {
			for _, literal := range colorLiteral.FindAllString(block[1], -1) {
				if !seen[literal] {
					seen[literal] = true
					out = append(out, file+": color literal "+literal+" outside components/ui/tokens.css")
				}
			}
		}
	}
	sort.Strings(out)
	return out
}
