package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

var (
	markdownLink   = regexp.MustCompile(`\]\(([^)\s]*)\)`)
	markdownHead   = regexp.MustCompile(`(?m)^#{1,6}\s+(.+?)\s*#*\s*$`)
	testReference  = regexp.MustCompile("`(Test[A-Za-z0-9_]+)`")
	pathReference  = regexp.MustCompile("`((?:internal|cmd|frontend|docs|scripts|i18n)/[^`\\s]+)`")
	testDefinition = regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]+)\(`)
	fencedBlock    = regexp.MustCompile("(?s)```.*?```")
)

var generatedPathPrefixes = []string{"frontend/dist", "frontend/build"}

func TestDocLinks(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	docs, err := markdownFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) == 0 {
		t.Fatal("no markdown files found")
	}
	tests, err := definedTests(root)
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]map[string]bool{}
	anchorsOf := func(path string) map[string]bool {
		if a, ok := anchors[path]; ok {
			return a
		}
		src, err := os.ReadFile(path)
		if err != nil {
			anchors[path] = nil
			return nil
		}
		anchors[path] = headingAnchors(string(src))
		return anchors[path]
	}
	for _, doc := range docs {
		src, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, doc)
		for _, v := range docLinkViolations(rel, string(src), root, filepath.Dir(doc), tests, anchorsOf) {
			t.Error(v)
		}
	}
}

func docLinkViolations(name, src, root, dir string, tests map[string]bool, anchorsOf func(string) map[string]bool) []string {
	var out []string
	add := func(offset int, msg string) {
		out = append(out, name+":"+strconv.Itoa(1+strings.Count(src[:offset], "\n"))+": "+msg)
	}
	text := fencedBlock.ReplaceAllStringFunc(src, func(s string) string {
		return strings.Repeat("\n", strings.Count(s, "\n"))
	})
	for _, m := range markdownLink.FindAllStringSubmatchIndex(text, -1) {
		target := text[m[2]:m[3]]
		if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		file, anchor, _ := strings.Cut(target, "#")
		path := filepath.Join(dir, file)
		if file == "" {
			path = filepath.Join(dir, filepath.Base(name))
		} else if _, err := os.Stat(path); err != nil {
			add(m[0], "broken link "+target)
			continue
		}
		if anchor == "" || !strings.HasSuffix(path, ".md") {
			continue
		}
		if !anchorsOf(path)[anchor] {
			add(m[0], "missing anchor "+target)
		}
	}
	for _, m := range testReference.FindAllStringSubmatchIndex(text, -1) {
		if name := text[m[2]:m[3]]; !tests[name] {
			add(m[0], "unknown test "+name)
		}
	}
	for _, m := range pathReference.FindAllStringSubmatchIndex(text, -1) {
		p := strings.TrimRight(text[m[2]:m[3]], "/")
		if strings.ContainsAny(p, "<>*{}") || generatedPath(p) {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
			add(m[0], "missing path "+p)
		}
	}
	return out
}

func generatedPath(p string) bool {
	for _, g := range generatedPathPrefixes {
		if p == g || strings.HasPrefix(p, g+"/") {
			return true
		}
	}
	return false
}

func headingAnchors(src string) map[string]bool {
	text := fencedBlock.ReplaceAllString(src, "")
	out := map[string]bool{}
	seen := map[string]int{}
	for _, m := range markdownHead.FindAllStringSubmatch(text, -1) {
		slug := headingSlug(m[1])
		if n := seen[slug]; n > 0 {
			out[slug+"-"+strconv.Itoa(n)] = true
		} else {
			out[slug] = true
		}
		seen[slug]++
	}
	return out
}

func headingSlug(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func markdownFiles(root string) ([]string, error) {
	var out []string
	for _, pattern := range []string{"*.md", "docs/*.md"} {
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		out = append(out, matches...)
	}
	sort.Strings(out)
	return out, nil
}

func definedTests(root string) (map[string]bool, error) {
	out := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".idea", ".local", "node_modules", "build", "bin":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range testDefinition.FindAllStringSubmatch(string(src), -1) {
			out[m[1]] = true
		}
		return nil
	})
	return out, err
}

func TestDocLinkCheckerRejectsBrokenReferences(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("# Title\n\n## 9.2 Sub Part\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "# Doc\n\n" +
		"[ok](other.md#92-sub-part) [self](#doc) [web](https://example.com/x)\n" +
		"[gone](missing.md) [bad](other.md#nope)\n" +
		"`TestKnown` `TestUnknown`\n" +
		"`docs/other.md` `internal/provider/<agent>` `frontend/dist/x` `docs/nowhere.md`\n" +
		"```\n[ignored](missing.md) `TestIgnored`\n```\n"
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "other.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	anchorsOf := func(path string) map[string]bool {
		b, _ := os.ReadFile(path)
		return headingAnchors(string(b))
	}
	got := docLinkViolations("doc.md", src, dir, dir, map[string]bool{"TestKnown": true}, anchorsOf)
	want := []string{
		"doc.md:4: broken link missing.md",
		"doc.md:4: missing anchor other.md#nope",
		"doc.md:5: unknown test TestUnknown",
		"doc.md:6: missing path docs/nowhere.md",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
