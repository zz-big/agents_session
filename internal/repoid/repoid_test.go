package repoid

import "testing"

func TestCanonical(t *testing.T) {
	same := []string{
		"git@github.com:Org/Repo.git",
		"https://github.com/org/repo",
		"https://github.com/org/repo.git/",
		"https://user:token@github.com/org/repo.git",
		"ssh://git@github.com:22/org/repo.git",
		"git://github.com/org/repo",
		"github.com:org/repo",
	}
	for _, raw := range same {
		got, ok := Canonical(raw)
		if !ok || got != "github.com/org/repo" {
			t.Errorf("Canonical(%q) = %q, %v; want github.com/org/repo", raw, got, ok)
		}
	}
	if got, ok := Canonical("git@work-alias:team/project.git"); !ok || got != "work-alias/team/project" {
		t.Errorf("ssh alias kept as written: got %q, %v", got, ok)
	}
	if got, ok := Canonical("https://gitlab.example.com/group/sub/project.git"); !ok || got != "gitlab.example.com/group/sub/project" {
		t.Errorf("nested groups: got %q, %v", got, ok)
	}
	for _, raw := range []string{"", "  ", "/Users/me/repo", "file:///Users/me/repo", "https://github.com/", "repo"} {
		if got, ok := Canonical(raw); ok {
			t.Errorf("Canonical(%q) = %q, want no identifier", raw, got)
		}
	}
}

func TestFilterAcceptsRemotesAndCanonicalIDsInAnyCase(t *testing.T) {
	for _, input := range []string{"GitHub.com/Org/Repo", "github.com/org/repo.git", " github.com/org/repo/ ", "git@github.com:Org/Repo.git", "https://github.com/org/repo"} {
		if got := Filter(input); got != "github.com/org/repo" {
			t.Errorf("Filter(%q) = %q, want github.com/org/repo", input, got)
		}
	}
}

func TestRedactDropsCredentialsQueryAndFragmentButKeepsSSHUsers(t *testing.T) {
	for raw, want := range map[string]string{
		"https://user:token@example.com/team/project.git":      "https://example.com/team/project.git",
		"https://token@example.com/team/project":               "https://example.com/team/project",
		"https://example.com/team/project.git?private=1#readme": "https://example.com/team/project.git",
		"ssh://git@example.com:2222/team/project.git":           "ssh://example.com:2222/team/project.git",
		"git@example.com:team/project.git":                      "git@example.com:team/project.git",
		"/srv/git/project.git":                                  "/srv/git/project.git",
		"https://example.com/team/project":                      "https://example.com/team/project",
	} {
		if got := Redact(raw); got != want {
			t.Errorf("Redact(%q) = %q, want %q", raw, got, want)
		}
	}
}
