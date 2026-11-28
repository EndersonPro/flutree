// Package profile reads team profile files from a local path or an https URL.
package profile

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

const (
	// MaxBytes is the largest profile file accepted (a profile is a few hundred bytes).
	MaxBytes = 1 << 20
	// Timeout bounds one fetch.
	Timeout = 15 * time.Second
	// maxRedirects bounds the redirect chain of one fetch.
	maxRedirects = 5
)

// Source reads a profile file. A source that contains "://" is a URL and must
// be https; anything else is a local path. It never fetches on its own.
type Source struct {
	client *http.Client
}

// NewSource builds a Source with the default client (system trust store).
func NewSource() *Source { return NewSourceWithClient(nil) }

// NewSourceWithClient builds a Source around client (nil: a default one); tests
// inject a client that trusts an httptest TLS server. The redirect policy and
// the timeout are always applied.
func NewSourceWithClient(client *http.Client) *Source {
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.Timeout = Timeout
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return fmt.Errorf("refusing a redirect to a non-https URL")
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		return nil
	}
	return &Source{client: &c}
}

// IsURL reports whether source names a URL (as opposed to a local path).
func IsURL(source string) bool { return strings.Contains(source, "://") }

// ValidateSource checks the shape of a source without reading it: a URL must be
// https. It is what `config set profile.source` runs.
func ValidateSource(source string) error {
	s := strings.TrimSpace(source)
	if s == "" {
		return domain.NewError(domain.CategoryInput, 2, "The profile source is empty.", "Pass a file path or an https URL.", nil)
	}
	if !IsURL(s) {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return domain.NewError(domain.CategoryInput, 2, "Invalid profile URL.", domain.RedactURLCredentials(s), err)
	}
	if u.Scheme != "https" {
		return domain.NewError(domain.CategoryInput, 2, "Only https URLs are accepted as a profile source.",
			"'"+u.Scheme+"' is refused: use an https:// URL or a local file.", nil)
	}
	return nil
}

// Read returns the bytes of the file or URL, bounded by MaxBytes. A failed
// fetch is a typed error (errors.Is(err, domain.ErrFetchFailed)).
func (s *Source) Read(source string) ([]byte, error) {
	source = strings.TrimSpace(source)
	if err := ValidateSource(source); err != nil {
		return nil, err
	}
	if !IsURL(source) {
		return readFile(source)
	}
	return s.fetch(source)
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, domain.NewError(domain.CategoryInput, 2, "Cannot read the profile file.", path, err)
	}
	defer f.Close()
	return readBounded(f, path)
}

func readBounded(r io.Reader, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, domain.NewError(domain.CategoryInput, 2, "Cannot read the profile.", domain.RedactURLCredentials(label), err)
	}
	if len(data) > MaxBytes {
		return nil, domain.NewError(domain.CategoryInput, 2, fmt.Sprintf("The profile is larger than %d bytes.", MaxBytes),
			"A profile is a small YAML document; refusing to read "+domain.RedactURLCredentials(label)+".", nil)
	}
	return data, nil
}

func (s *Source) fetch(source string) ([]byte, error) {
	shown := domain.RedactURLCredentials(source)
	fail := func(detail string, cause error) error {
		wrapped := domain.ErrFetchFailed
		if cause != nil {
			wrapped = errors.Join(domain.ErrFetchFailed, cause)
		}
		return domain.NewError(domain.CategoryPrecondition, 3, "Failed to fetch the profile from "+shown+".",
			detail+" The local profile was not changed; check the URL and the network, or import a local file.", wrapped)
	}
	resp, err := s.client.Get(source)
	if err != nil {
		// url.Error repeats the URL (with credentials); the redacted form is shown above.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			return nil, fail(domain.RedactURLCredentials(uerr.Err.Error())+".", err)
		}
		return nil, fail(domain.RedactURLCredentials(err.Error())+".", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fail(fmt.Sprintf("The server answered HTTP %d.", resp.StatusCode), nil)
	}
	data, err := readBounded(resp.Body, source)
	if err != nil {
		var app *domain.AppError
		if errors.As(err, &app) && strings.Contains(app.Message, "larger than") {
			return nil, err
		}
		return nil, fail("The response could not be read.", err)
	}
	return data, nil
}
