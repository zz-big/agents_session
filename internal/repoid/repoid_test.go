package repoid

import "testing"

func TestRedactDropsCredentialsQueryAndFragmentButKeepsSSHUsers(t *testing.T) {
	for raw, want := range map[string]string{
		"https://user:token@example.com/team/project.git":       "https://example.com/team/project.git",
		"https://token@example.com/team/project":                "https://example.com/team/project",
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
