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

func TestDigitReferencesAndExplicitLiteralContexts(t *testing.T) {
	for _, text := range []string{
		"token=access_token2", "password=options.password1", "token=config2.access_token",
		`token=config2.tokens["active"]`, "secret=loadSecret2()", "token=variable123",
		"token=fakeValue12345678", // ambiguous bare identifier, not a known key format
	} {
		if got, matches := Apply(text); got != text || len(matches) != 0 {
			t.Errorf("code reference changed: %q => %q", text, got)
		}
	}
	for _, text := range []string{
		`token="fakeValue12345678"`, "export token=fakeValue12345678",
		"TOKEN=fakeValue12345678", "--token=fakeValue12345678",
		"x-api-key: fakeValue12345678",
	} {
		if got, matches := Apply(text); !strings.Contains(got, "[redacted:assignment]") || len(matches) != 1 {
			t.Errorf("explicit literal missed: %q", got)
		}
	}
}
func TestAcronymCredentialKeysAndMetadata(t *testing.T) {
	for _, key := range []string{"DBPassword", "APISecret", "APIToken", "HTTPPassword", "APIKey", "apiKey", "GITHUB_TOKEN"} {
		text := key + `="made-up-value"`
		got, matches := Apply(text)
		if got != key+"=[redacted:assignment]" || len(matches) != 1 {
			t.Errorf("credential key missed: %q", got)
		}
	}
	for _, text := range []string{
		"API_KEY_FILE=/work/key.txt", "APIKeyFile=/work/key.txt", "DBPasswordSource=environment1",
		"APITokenType=bearer12", "HTTPPasswordPath=./fake-secret", "TOKEN_COUNT=12345678",
	} {
		if got, matches := Apply(text); got != text || len(matches) != 0 {
			t.Errorf("metadata changed: %q => %q", text, got)
		}
	}
}

// Bare values that are data by their context or shape, with made-up values,
// and the code-like neighbours that must stay intact.
func TestQueryYAMLQuotedArgumentsAndGeneratedValues(t *testing.T) {
	for _, text := range []string{
		"https://example.com/cb?token=madeUpValue123",
		"https://example.com/cb?a=1&access_token=madeUpValue123",
		"password: s3cretPass123",
		"db:\n  password: s3cretPass123\n",
		"- api_key: madeUpKey123  # comment",
		`curl -d "token=madeUpValue123" https://example.com`,
	} {
		if got, m := Apply(text); !strings.Contains(got, "[redacted:assignment]") || len(m) != 1 {
			t.Errorf("literal missed: %q => %q", text, got)
		}
	}
	for _, text := range []string{
		"token=access_token2", "token=config2.access_token", "token=getAccessTokenForUser123",
		"  token: config.accessToken", "  token: tokenValue2,", `{"token": tokenVar2}`,
		"token := makeToken123", "  password: options.password1",
		// A value's shape never overrides a code reading: protocol versions
		// and encoding names make identifiers look generated.
		"token=oauth2ClientForV1AndV2", "secret=base64ToUtf8DecoderV2", "token=sha256Hmac512V2Key3",
	} {
		if got, m := Apply(text); got != text || len(m) != 0 {
			t.Errorf("code changed: %q => %q", text, got)
		}
	}
}

// A URL query value runs to the next parameter or the fragment, with its
// percent-encoded bytes; it is replaced whole and nothing after it is.
func TestQueryValuesAreReplacedWhole(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"?token=fakeValue123%2FsecretTail123", "?token=[redacted:assignment]"},
		{"?token=madeUpValue123 [ordinary]", "?token=[redacted:assignment] [ordinary]"},
		{"?token=ab%2Fcdefgh%3D%3D", "?token=[redacted:assignment]"},
		{"?token=madeUp%3D%3D&next=page2", "?token=[redacted:assignment]&next=page2"},
		{"https://example.com/cb?a=1&access_token=madeUpValue123#section", "https://example.com/cb?a=1&access_token=[redacted:assignment]#section"},
	} {
		if got, m := Apply(tc.text); got != tc.want || len(m) != 1 {
			t.Errorf("%q => %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestQuotedArgumentValuesAreReplacedWhole(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{`curl -d "token=fakeValue123%2FsecretTail123" https://example.com`, `curl -d "token=[redacted:assignment]" https://example.com`},
		{`curl -d 'token=ab%2Fcdefgh%3D%3D' next`, `curl -d 'token=[redacted:assignment]' next`},
		{`curl -d "token=fakeValue123&next=ordinary" next`, `curl -d "token=[redacted:assignment]" next`},
		{`curl -d "token=fake\"secretTail123" next`, `curl -d "token=[redacted:assignment]" next`},
		{`curl -d "token=fake'encoded%2Ftail" next`, `curl -d "token=[redacted:assignment]" next`},
	} {
		got, matches := Apply(tc.text)
		if got != tc.want || len(matches) != 1 {
			t.Errorf("argument: %q => %q", tc.text, got)
			continue
		}
		span := tc.text[matches[0].Start:matches[0].End]
		if strings.Contains(span, " next") || strings.Contains(span, "https://") {
			t.Fatal("argument boundary exceeded")
		}
	}
	for _, text := range []string{`curl -d "token=" next`, `curl -d "token=${TOKEN}" next`, `curl -d "token=short" next`} {
		if got, m := Apply(text); got != text || len(m) != 0 {
			t.Errorf("non-credential argument changed: %q", got)
		}
	}
}
func TestYAMLValuesDistinguishHashesFromComments(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"password: s3cretPass123#secretTail456", "password: [redacted:assignment]"},
		{"password: ab%2Fcdefgh%3D%3D", "password: [redacted:assignment]"},
		{"password: s3cretPass123 # ordinary comment", "password: [redacted:assignment] # ordinary comment"},
		{"password: s3cretPass123\t# ordinary comment", "password: [redacted:assignment]\t# ordinary comment"},
		{"db:\n  PASSWORD: fakeValue123#tail  # comment\nnext: ordinary", "db:\n  PASSWORD: [redacted:assignment]  # comment\nnext: ordinary"},
		{"- api-key: fakeValue123#tail", "- api-key: [redacted:assignment]"},
		{"password: fake secret with spaces # comment", "password: [redacted:assignment] # comment"},
	} {
		got, m := Apply(tc.text)
		if got != tc.want || len(m) != 1 {
			t.Errorf("YAML: %q => %q", tc.text, got)
		}
	}
	for _, text := range []string{"token: config.accessToken", "token: tokenValue2,", "token: getAccessToken()", "token: ${TOKEN}", "password: str = DEFAULT_PASSWORD", "token: str | None"} {
		if got, m := Apply(text); got != text || len(m) != 0 {
			t.Errorf("code/placeholder changed: %q", got)
		}
	}
}

func TestQuotedArgumentsStayOpaque(t *testing.T) {
	text := `curl -d "token=fakeValue123%2Ftail&next=ordinary#secretTail123" next`
	got, matches := Apply(text)
	if got != `curl -d "token=[redacted:assignment]" next` || len(matches) != 1 {
		t.Fatalf("opaque argument: %q %+v", got, matches)
	}
}

// A quoted shell command may start with env assignments: only the assigned
// word is the value, and the command after it stays readable.
func TestEnvAssignmentsInQuotedCommands(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{`sh -c "API_TOKEN=madeUpValue123 ./run.sh --flag"`, `sh -c "API_TOKEN=[redacted:assignment] ./run.sh --flag"`},
		{`bash -lc 'DB_PASSWORD=madeUp\ Value123 make test'`, `bash -lc 'DB_PASSWORD=[redacted:assignment] make test'`},
		{`zsh -lc "API_TOKEN=madeUpValue123"`, `zsh -lc "API_TOKEN=[redacted:assignment]"`},
	} {
		if got, m := Apply(tc.text); got != tc.want || len(m) != 1 {
			t.Errorf("%q => %q, want %q", tc.text, got, tc.want)
		}
	}
	// Switches named after a credential are configuration, not the credential.
	for _, text := range []string{`bash -lc "AUTH_TOKEN_ENABLED=1 make test --verbose"`, `sh -c "SECRET_SCAN_DISABLED=disabled ./ci.sh"`, "API_TOKEN_ENABLED=required"} {
		if got, m := Apply(text); got != text || len(m) != 0 {
			t.Errorf("switch changed: %q => %q", text, got)
		}
	}
}

func TestQuotedFieldContextBoundaries(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{`curl -d "PASSWORD=fake secret tail123" https://example.com`, `curl -d "PASSWORD=[redacted:assignment]" https://example.com`},
		{`curl -d 'PASSWORD=fakeValue123 secret tail' next`, `curl -d 'PASSWORD=[redacted:assignment]' next`},
		{`curl -d "ordinary=x&token=fakeValue123#secretTail456" next`, `curl -d "ordinary=x&token=[redacted:assignment]" next`},
		{`curl -d 'ordinary=x&token=ab%2Ftail123#secretTail456' next`, `curl -d 'ordinary=x&token=[redacted:assignment]' next`},
		{`curl -d "ordinary=x&token=fakeValue123&next=ordinary#tail" next`, `curl -d "ordinary=x&token=[redacted:assignment]" next`},
		{`curl "https://example.com/?ordinary=x&token=fakeValue123#section" next`, `curl "https://example.com/?ordinary=x&token=[redacted:assignment]#section" next`},
		{`printf "PASSWORD=fake secret tail123"`, `printf "PASSWORD=[redacted:assignment]"`},
		{`printf -c "PASSWORD=fake secret tail123"`, `printf -c "PASSWORD=[redacted:assignment]"`},
		{`sh -c "PASSWORD=fakeValue123 make test"`, `sh -c "PASSWORD=[redacted:assignment] make test"`},
		{`/bin/bash -lc 'DB_PASSWORD=madeUpValue123 make test'`, `/bin/bash -lc 'DB_PASSWORD=[redacted:assignment] make test'`},
	} {
		got, matches := Apply(tc.text)
		if got != tc.want || len(matches) != 1 {
			t.Errorf("%q => %q (%+v), want %q", tc.text, got, matches, tc.want)
		}
	}
}

func TestQuotedFieldScopesStayIndependent(t *testing.T) {
	text := `curl "https://example.com/?token=fakeValue123#section" -d "ordinary=x&token=fakeValue456#tail" next`
	want := `curl "https://example.com/?token=[redacted:assignment]#section" -d "ordinary=x&token=[redacted:assignment]" next`
	got, matches := Apply(text)
	if got != want || len(matches) != 2 {
		t.Fatalf("%q %+v", got, matches)
	}
}
