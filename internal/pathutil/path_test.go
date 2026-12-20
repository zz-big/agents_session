package pathutil

import (
	"net/url"
	"testing"
)

func TestPathsRetainTheirVolumeAndBoundary(t *testing.T) {
	for _, tc := range []struct{ input, clean, parent string }{
		{`c:\work\example\..\next`, "C:/work/next", "C:/work"},
		{"C:/", "C:/", "C:/"},
		{`\\?\C:\work\example`, "C:/work/example", "C:/work"},
		{`\\?\UNC\server\share\project`, `\\server\share/project`, `\\server\share/`},
		{`\\server\share\..\project`, `\\server\share/project`, `\\server\share/`},
		{`\\server\share`, `\\server\share/`, `\\server\share/`},
		{"//server/share/project", "/server/share/project", "/server/share"},
		{`/work/\name/child`, `/work/\name/child`, `/work/\name`},
	} {
		if got := Clean(tc.input); got != tc.clean || Dir(got) != tc.parent || !IsAbs(got) {
			t.Fatalf("%q: %q parent %q", tc.input, got, Dir(got))
		}
	}
	if !Same(`c:\Work\Project`, "C:/work/project/") || !Under("C:/work/project", `c:\WORK\project\sub`) || Same("/Work", "/work") || Under("/Work", "/work/sub") {
		t.Fatal("Windows paths compare without case and POSIX paths with it")
	}
	if got := Join("C:/work", `..\..\other`); got != "C:/other" {
		t.Fatal(got)
	}
	if got := Join(`\\server\share`, `..\other`); got != `\\server\share/other` {
		t.Fatal(got)
	}
}

func TestFileURIEncodesDrivePaths(t *testing.T) {
	u := FileURI(`C:\work\a #.db`)
	if got := u.String(); got != "file:///C:/work/a%20%23.db" {
		t.Fatal(got)
	}
	if got := FromFileURI(&u); got != "C:/work/a #.db" {
		t.Fatal(got)
	}
	share, err := url.Parse("file://server/share/folder")
	if err != nil || FromFileURI(share) != `\\server\share/folder` {
		t.Fatal(share, err)
	}
	if got := FileURI(`\\server\share\a.db`); got.String() != "file:////server/share/a.db" {
		t.Fatal(got.String())
	}
}
