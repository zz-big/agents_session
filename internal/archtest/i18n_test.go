package archtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var catalogs = []string{"desktop.zh-CN.json", "desktop.en.json"}

func TestEveryCatalogHasTheSameKeysAndPlaceholders(t *testing.T) {
	var shapes []map[string][]string
	for _, name := range catalogs {
		data, err := os.ReadFile(filepath.Join("..", "..", "i18n", name))
		if err != nil {
			t.Fatal(err)
		}
		var catalog map[string]any
		if err := json.Unmarshal(data, &catalog); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		shapes = append(shapes, catalogShape("", catalog))
	}
	for i := 1; i < len(shapes); i++ {
		for _, problem := range catalogDifferences(catalogs[0], shapes[0], catalogs[i], shapes[i]) {
			t.Error(problem)
		}
	}
}

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

func catalogShape(prefix string, catalog map[string]any) map[string][]string {
	out := map[string][]string{}
	for key, value := range catalog {
		path := prefix + key
		switch v := value.(type) {
		case map[string]any:
			for k, p := range catalogShape(path+".", v) {
				out[k] = p
			}
		case string:
			names := []string{}
			for _, m := range placeholder.FindAllStringSubmatch(v, -1) {
				names = append(names, m[1])
			}
			slices.Sort(names)
			out[path] = slices.Compact(names)
		default:
			out[path] = []string{"<not text>"}
		}
	}
	return out
}

func catalogDifferences(baseName string, base map[string][]string, name string, other map[string][]string) []string {
	var out []string
	for key, want := range base {
		got, ok := other[key]
		switch {
		case !ok:
			out = append(out, name+`: missing "`+key+`"`)
		case !slices.Equal(got, want):
			out = append(out, name+`: "`+key+`" has placeholders [`+strings.Join(got, " ")+`], `+baseName+` has [`+strings.Join(want, " ")+`]`)
		}
	}
	for key := range other {
		if _, ok := base[key]; !ok {
			out = append(out, name+`: extra "`+key+`"`)
		}
	}
	slices.Sort(out)
	return out
}
