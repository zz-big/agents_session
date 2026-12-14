package archtest

import (
	"os"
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
	root := repoRoot(t)
	checked := 0
	err := walkRepo(root, nil, func(path, rel string) error {
		if !strings.HasSuffix(path, ".go") || rel == "internal/archtest/errcheck_test.go" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		for _, v := range errorCheckViolations(rel, string(src)) {
			t.Error(v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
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
