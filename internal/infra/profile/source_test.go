package profile

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// tlsSource returns a Source whose client trusts the test server.
func tlsSource(t *testing.T, handler http.Handler) (*Source, *httptest.Server) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	return NewSourceWithClient(srv.Client()), srv
}

func TestReadFetchesHTTPSAndReturnsTheBody(t *testing.T) {
	src, srv := tlsSource(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("schema: flutree.profile/v1\n"))
	}))
	got, err := src.Read(srv.URL + "/p.yaml")
	if err != nil || string(got) != "schema: flutree.profile/v1\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReadRefusesPlainHTTPWithoutConnecting(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	_, err := NewSource().Read(srv.URL + "/p.yaml")
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected an https-only error, got %v", err)
	}
	if hits != 0 {
		t.Fatal("http must never be contacted")
	}
	var app *domain.AppError
	if !errors.As(err, &app) || app.Category != domain.CategoryInput {
		t.Fatalf("want an input error, got %#v", err)
	}
}

func TestReadRefusesARedirectToHTTP(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer plain.Close()
	src, srv := tlsSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/p.yaml", http.StatusFound)
	}))
	_, err := src.Read(srv.URL + "/p.yaml")
	if !errors.Is(err, domain.ErrFetchFailed) {
		t.Fatalf("a redirect to http must be a typed fetch error, got %v", err)
	}
}

func TestReadFollowsAnHTTPSRedirect(t *testing.T) {
	src, srv := tlsSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			_, _ = w.Write([]byte("ok"))
			return
		}
		http.Redirect(w, r, "/final", http.StatusFound)
	}))
	got, err := src.Read(srv.URL + "/start")
	if err != nil || string(got) != "ok" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReadHTTPErrorStatusIsATypedFetchError(t *testing.T) {
	src, srv := tlsSource(t, http.NotFoundHandler())
	_, err := src.Read(srv.URL + "/missing")
	if !errors.Is(err, domain.ErrFetchFailed) || !strings.Contains(err.Error(), "Failed to fetch") {
		t.Fatalf("got %v", err)
	}
}

func TestReadUnreachableHostIsATypedFetchErrorWithoutCredentials(t *testing.T) {
	src := NewSource()
	_, err := src.Read("https://user:topsecret@127.0.0.1:1/p.yaml")
	if !errors.Is(err, domain.ErrFetchFailed) {
		t.Fatalf("got %v", err)
	}
	var app *domain.AppError
	if !errors.As(err, &app) || strings.Contains(app.Message+app.Hint, "topsecret") {
		t.Fatalf("credentials leaked: %#v", err)
	}
}

func TestReadRefusesAResponseOverTheSizeLimit(t *testing.T) {
	src, srv := tlsSource(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", MaxBytes+10)))
	}))
	_, err := src.Read(srv.URL + "/big")
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("got %v", err)
	}
}

func TestReadLocalFileAndMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.yaml")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := NewSource().Read(path)
	if err != nil || string(got) != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := NewSource().Read(path + ".nope"); err == nil {
		t.Fatal("a missing file must be an error")
	}
}

func TestValidateSource(t *testing.T) {
	for _, ok := range []string{"./p.yaml", "/abs/p.yaml", "https://example.com/p.yaml"} {
		if err := ValidateSource(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "http://example.com/p.yaml", "ftp://example.com/p", "file:///etc/passwd"} {
		if err := ValidateSource(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
