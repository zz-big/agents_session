package redact

import (
	"strings"
	"testing"
)

func TestAssignmentBareCredentialsStillMatch(t *testing.T) {
	for _, literal := range []string{"example-secret-value", "1234567890", "fake+credential/value=="} {
		got, matches := Apply("token=" + literal)
		if got != "token=[redacted:assignment]" || len(matches) != 1 {
			t.Errorf("bare credential: %q", got)
		}
	}
	got, matches := Apply(`password="fake\"sk-` + strings.Repeat("a", 25) + `"`)
	if got != "password=[redacted:assignment]" || len(matches) != 1 {
		t.Fatal("overlap", got, matches)
	}
}

func TestAssignmentDoesNotSuppressMultilinePrivateKeys(t *testing.T) {
	block := "-----BEGIN PRIVATE KEY-----\nfake material\n-----END PRIVATE KEY-----"
	for _, suffix := range []string{"", "\""} {
		text := "secret=\"" + block + suffix
		got, matches := Apply(text)
		if got != "secret=\"[redacted:private_key]"+suffix || len(matches) != 1 || matches[0].Type != "private_key" {
			t.Fatalf("multiline coverage: %q %+v", got, matches)
		}
	}
}

func TestCommonCredentialFormsAreRedacted(t *testing.T) {
	for _, tc := range []struct{ text, want, kind string }{
		{`token="fakeValue12345678"`, "token=[redacted:assignment]", "assignment"},
		{"GITHUB_TOKEN=fakeValue12345678", "GITHUB_TOKEN=[redacted:assignment]", "assignment"},
		{"export DB_PASSWORD=fakeValue12345678", "export DB_PASSWORD=[redacted:assignment]", "assignment"},
		{"AWS_SECRET_ACCESS_KEY=fakeValue12345678abcd", "AWS_SECRET_ACCESS_KEY=[redacted:assignment]", "assignment"},
		{"API_KEY=fakeValue12345678", "API_KEY=[redacted:assignment]", "assignment"},
		{"--token=fakeValue12345678", "--token=[redacted:assignment]", "assignment"},
		{"x-api-key: fakeValue12345678", "x-api-key: [redacted:assignment]", "assignment"},
		{`{"password": "fake-made-up-pw"}`, `{"password": [redacted:assignment]}`, "assignment"},
		{`{"accessToken":"fakeValue12345678"}`, `{"accessToken":[redacted:assignment]}`, "assignment"},
		{`password: "fakeValue12345678"`, "password: [redacted:assignment]", "assignment"},
		{"config.token = 'fakeValue12345678'", "config.token = [redacted:assignment]", "assignment"},
		{"Authorization: Bearer fakeBearerValue1234567890", "Authorization: Bearer [redacted:bearer]", "bearer"},
		{"key AIza" + strings.Repeat("F", 35), "key [redacted:api_key]", "api_key"},
	} {
		got, m := Apply(tc.text)
		if got != tc.want || len(m) != 1 || m[0].Type != tc.kind {
			t.Errorf("%q => %q %+v", tc.text, got, m)
		}
	}
}
