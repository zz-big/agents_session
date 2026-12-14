package archtest

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

var networkPackages = []string{"internal/remote", "internal/remote/tailnet"}

func networkImport(path string) bool {
	return path == "net" || strings.HasPrefix(path, "net/") && path != "net/url" ||
		path == "tailscale.com" || strings.HasPrefix(path, "tailscale.com/") || strings.HasPrefix(path, "golang.org/x/net/")
}

func TestOnlyRemoteAccessUsesTheNetwork(t *testing.T) {
	root := repoRoot(t)
	checked := 0
	err := walkRepo(root, func(string) bool { return false }, func(path, rel string) error {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		dir := rel[:max(strings.LastIndex(rel, "/"), 0)]
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if networkImport(p) && !contains(networkPackages, dir) {
				t.Errorf("%s imports %s; only %v may use the network", rel, p, networkPackages)
			}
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

func TestNetworkImportsIncludeTailscaleButNotURLParsing(t *testing.T) {
	for path, want := range map[string]bool{"net/http": true, "net": true, "tailscale.com/tsnet": true, "golang.org/x/net/http2": true, "net/url": false, "encoding/json": false} {
		if networkImport(path) != want {
			t.Errorf("networkImport(%q) = %v, want %v", path, !want, want)
		}
	}
}
