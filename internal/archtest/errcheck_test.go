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
