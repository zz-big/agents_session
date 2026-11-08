package redact

import (
	"strings"
	"testing"
)

func TestAssignmentPreservesCodeReferences(t *testing.T) {
	for _, text := range []string{
		"token=access_token", "password=options.password", `token=os.environ["API_TOKEN"]`,
		"secret=get_secret()", "token=get_token ()", "token=config.auth.accessToken",
		"token=${ACCESS_TOKEN}", "password=", `password=""`, "token=short",
	} {
		got, matches := Apply(text)
		if got != text || len(matches) != 0 {
			t.Errorf("ordinary code changed: %q => %q", text, got)
		}
	}
}

func TestAssignmentQuotedValuesAndOffsets(t *testing.T) {
	for _, literal := range []string{
		`"fake\"secret-tail"`, `'fake\'secret-tail'`, `"fake\\"`,
		`"fake\\\"secret-tail"`, `"fake secret with spaces"`, `'fake secret with spaces'`,
	} {
		text := "before password=" + literal + "; after"
		got, matches := Apply(text)
		if got != "before password=[redacted:assignment]; after" || len(matches) != 1 {
			t.Errorf("quoted value: %q => %q", text, got)
			continue
		}
		m := matches[0]
		if text[m.Start:m.End] != literal {
			t.Errorf("offsets: %+v", m)
		}
	}
}

func TestAssignmentBareCredentialsStillMatch(t *testing.T) {
	for _, literal := range []string{"example-secret-value", "1234567890", "fake+credential/value=="} {
		got, matches := Apply("token=" + literal)
		if got != "token=[redacted:assignment]" || len(matches) != 1 {
			t.Errorf("bare credential: %q", got)
		}
	}
	// Nested API keys remain one assignment match, using original offsets.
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

// The forms secrets usually take in transcripts: env files and shell exports,
// JSON and YAML, code assignments, and HTTP authorization headers. Values are
// made up; each must be replaced and leave its key readable.
func TestCommonCredentialFormsAreRedacted(t *testing.T) {
	for _, tc := range []struct{ text, want, kind string }{
		{"token=fakeValue12345678", "token=[redacted:assignment]", "assignment"},
		{"GITHUB_TOKEN=fakeValue12345678", "GITHUB_TOKEN=[redacted:assignment]", "assignment"},
		{"export DB_PASSWORD=fakeValue12345678", "export DB_PASSWORD=[redacted:assignment]", "assignment"},
		{"AWS_SECRET_ACCESS_KEY=fakeValue12345678abcd", "AWS_SECRET_ACCESS_KEY=[redacted:assignment]", "assignment"},
		{"API_KEY=fakeValue12345678", "API_KEY=[redacted:assignment]", "assignment"},
		{"--token=fakeValue12345678", "--token=[redacted:assignment]", "assignment"},
		{"x-api-key: fakeValue12345678", "x-api-key: [redacted:assignment]", "assignment"},
		{`{"password": "fake-made-up-pw"}`, `{"password": [redacted:assignment]}`, "assignment"},
		{`{"accessToken":"fakeValue12345678"}`, `{"accessToken":[redacted:assignment]}`, "assignment"},
		{"password: fakeValue12345678", "password: [redacted:assignment]", "assignment"},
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

// Counts, types, placeholders and code references next to credential-like
// keys are not credentials.
func TestCredentialKeysWithOrdinaryValues(t *testing.T) {
	for _, text := range []string{
		"max_tokens=4096", `"max_tokens": 4096`, "token_count=12345678", `"total_tokens": 123456789`,
		"tokenizer=cl100k_base", "token: str", "password: string", `"password": "<your-password>"`,
		`secret: "${SECRET}"`, "self.password = password", "pwd=/work/team/project", "https://example.com/path",
		"Bearer short", "id_token: 42",
		"LLM_API_KEY_FILE=/work/team/secret-key.txt", "credentialSource: environment1", "token_type: bearer12",
		`"password": "./secrets/dev-password"`, "SECRET_PATH=~/work/fake-secret",
	} {
		if got, m := Apply(text); got != text || len(m) != 0 {
			t.Errorf("ordinary value changed: %q => %q", text, got)
		}
	}
}
