package remote_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/remote"
	"asx/internal/store"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

type overTheWire struct {
	*remote.Client
	store.Writer
	store.Health
	close func() error
}

func (s overTheWire) Close() error { return s.close() }

func allowAll(*http.Request) error { return nil }

func source(r store.Reader) remote.Source {
	return remote.Source{Reader: r, Projects: func() []string { return []string{"/work/a", "/work/b"} }}
}

func TestRemoteReaderPassesTheStoreContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Store {
		db := testkit.TempStore(t)
		srv := httptest.NewServer(remote.Handler(source(db), allowAll, replyOK(t)))
		t.Cleanup(srv.Close)
		return overTheWire{Client: remote.NewClient(srv.URL, srv.Client()), Writer: db, Health: db, close: func() error { return nil }}
	})
}

func TestForbiddenDevicesGetNothingAndSeeErrForbidden(t *testing.T) {
	db := testkit.TempStore(t)
	deny := func(*http.Request) error { return remote.ErrForbidden }
	srv := httptest.NewServer(remote.Handler(source(db), deny, replyOK(t)))
	defer srv.Close()
	_, err := remote.NewClient(srv.URL, srv.Client()).Counts(context.Background())
	if !errors.Is(err, remote.ErrForbidden) {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
}

func TestMissingSessionsStayNotFoundAcrossTheWire(t *testing.T) {
	db := testkit.TempStore(t)
	srv := httptest.NewServer(remote.Handler(source(db), allowAll, replyOK(t)))
	defer srv.Close()
	_, err := remote.NewClient(srv.URL, srv.Client()).GetSession(context.Background(), model.SessionKey{Agent: "codex", NativeID: "missing"})
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestAnUnreachableHostIsReportedAsSuch(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	_, err := remote.NewClient(url, http.DefaultClient).Counts(context.Background())
	if !errors.Is(err, remote.ErrUnreachable) {
		t.Fatalf("got %v, want ErrUnreachable", err)
	}
}

func TestAReplyThatIsNotFromAsxIsReportedAsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "<html>bad gateway</html>", http.StatusBadGateway)
	}))
	defer srv.Close()
	_, err := remote.NewClient(srv.URL, http.DefaultClient).Counts(context.Background())
	if !errors.Is(err, remote.ErrUnreachable) || !strings.Contains(err.Error(), "502") {
		t.Fatalf("got %v, want ErrUnreachable naming the 502", err)
	}
}

func TestErrorsFromTheHostNameTheHostAndWhatIsMissing(t *testing.T) {
	db := testkit.TempStore(t)
	srv := httptest.NewServer(remote.Handler(source(db), func(*http.Request) error { return nil }, replyOK(t)))
	defer srv.Close()
	_, err := remote.NewClient(srv.URL, http.DefaultClient).GetSession(context.Background(), model.SessionKey{Agent: "codex", NativeID: "missing"})
	want := strings.TrimPrefix(srv.URL, "http://") + ": session codex/missing: not found"
	if !errors.Is(err, store.ErrNotFound) || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func replyOK(t *testing.T) func(error) {
	return func(err error) { t.Errorf("reply failed: %v", err) }
}

type brokenWriter struct{ header http.Header }

func (b *brokenWriter) Header() http.Header       { return b.header }
func (b *brokenWriter) WriteHeader(int)           {}
func (b *brokenWriter) Write([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestRepliesThatCannotBeSentAreReported(t *testing.T) {
	var reported []error
	h := remote.Handler(source(testkit.TempStore(t)), func(*http.Request) error { return nil }, func(err error) { reported = append(reported, err) })
	req := httptest.NewRequest(http.MethodPost, "/v1/store/Counts", strings.NewReader("null"))
	h.ServeHTTP(&brokenWriter{header: http.Header{}}, req)
	if len(reported) != 1 || !strings.Contains(reported[0].Error(), "connection reset") || !strings.Contains(reported[0].Error(), "Counts") {
		t.Fatalf("reported %v", reported)
	}
}

func TestAJSONErrorPageWithoutAnAsxErrorIsReportedAsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream down"}`))
	}))
	defer srv.Close()
	_, err := remote.NewClient(srv.URL, http.DefaultClient).Counts(context.Background())
	if !errors.Is(err, remote.ErrUnreachable) || !strings.Contains(err.Error(), "502") {
		t.Fatalf("got %v, want ErrUnreachable naming the 502", err)
	}
}

func TestMalformedAndOversizedRequestsAreRejectedAsClientErrors(t *testing.T) {
	srv := httptest.NewServer(remote.Handler(source(testkit.TempStore(t)), allowAll, replyOK(t)))
	defer srv.Close()
	for _, c := range []struct {
		name string
		body string
		want int
	}{
		{"malformed", "{not json", http.StatusBadRequest},
		{"oversized", `"` + strings.Repeat("x", 2<<20) + `"`, http.StatusRequestEntityTooLarge},
	} {
		resp, err := http.Post(srv.URL+"/v1/store/ListSessions", "application/json", strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Fatalf("%s: status %d, want %d", c.name, resp.StatusCode, c.want)
		}
	}
}

func TestCaptureBookkeepingAndDiagnosticsAreNotServed(t *testing.T) {
	srv := httptest.NewServer(remote.Handler(source(testkit.TempStore(t)), allowAll, replyOK(t)))
	defer srv.Close()
	for _, method := range []string{"SourceState", "SourceErrors", "Diagnostics"} {
		resp, err := http.Post(srv.URL+"/v1/store/"+method, "application/json", strings.NewReader("0"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d, want %d", method, resp.StatusCode, http.StatusNotFound)
		}
	}
}

func TestProjectsComeFromTheQueriedMachine(t *testing.T) {
	srv := httptest.NewServer(remote.Handler(source(testkit.TempStore(t)), allowAll, replyOK(t)))
	defer srv.Close()
	got, err := remote.NewClient(srv.URL, srv.Client()).Projects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "/work/a,/work/b" {
		t.Fatalf("projects %v", got)
	}
}
