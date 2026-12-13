package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var unwrappingErrorChecks = regexp.MustCompile(`\bos\.Is(NotExist|Exist|Permission|Timeout)\(`)

func errorCheckViolations(rel, src string) []string {
	var out []string
	for i, line := range strings.Split(src, "\n") {
		if m := unwrappingErrorChecks.FindString(line); m != "" {
			out = append(out, rel+":"+strconv.Itoa(i+1)+": "+strings.TrimSuffix(m, "(")+" does not unwrap errors; use errors.Is with the fs error")
		}
	}
	return out
}

func TestErrorChecksUnwrap(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || filepath.Base(path) == "errcheck_test.go" {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			checked++
			rel, _ := filepath.Rel(root, path)
			for _, v := range errorCheckViolations(filepath.ToSlash(rel), string(src)) {
				t.Error(v)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked == 0 {
		t.Fatal("no files checked")
	}
}

func TestErrorCheckerFlagsOsIsHelpers(t *testing.T) {
	got := errorCheckViolations("x.go", "if os.IsNotExist(err) {\nif errors.Is(err, fs.ErrNotExist) {\n_ = os.IsPermission(err)")
	if len(got) != 2 || !strings.HasPrefix(got[0], "x.go:1:") || !strings.HasPrefix(got[1], "x.go:3:") {
		t.Fatalf("violations %v", got)
	}
}
