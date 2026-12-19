package update

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strings"
	"time"
)

const (
	// DefaultLatestURL is the redirecting "latest release" page. Requesting it
	// does not count against GitHub's unauthenticated REST API rate limit.
	DefaultLatestURL = "https://github.com/crathgeb/model-buddy/releases/latest"
	// DefaultDownloadBaseURL hosts release assets at <base>/v<version>/<asset>.
	DefaultDownloadBaseURL = "https://github.com/crathgeb/model-buddy/releases/download"
	// DefaultTagBaseURL hosts release pages at <base>/v<version>.
	DefaultTagBaseURL = "https://github.com/crathgeb/model-buddy/releases/tag"

	binaryName       = "model-buddy"
	maxChecksumsSize = 1 << 20   // 1 MiB
	maxArchiveSize   = 200 << 20 // 200 MiB
	maxBinarySize    = 300 << 20 // 300 MiB
)

// ErrReleaseUnavailable wraps network, checksum and archive failures while
// looking up or downloading a release.
var ErrReleaseUnavailable = errors.New("release unavailable")

// Release identifies a published release.
type Release struct {
	Version string `json:"version"` // MAJOR.MINOR.PATCH, no leading "v"
	URL     string `json:"url"`     // human-facing release page
}

// Source looks up and downloads releases. *ReleaseSource implements it;
// tests supply fakes.
type Source interface {
	Latest(ctx context.Context) (Release, error)
	// Download returns the verified, extracted model-buddy binary for version.
	Download(ctx context.Context, version string) ([]byte, error)
}

// ReleaseSource is the GitHub-backed Source. All URLs and the HTTP client are
// injectable so tests run fully offline against httptest servers.
type ReleaseSource struct {
	Client          *http.Client
	LatestURL       string
	DownloadBaseURL string
	TagBaseURL      string
	GOOS            string
	GOARCH          string
}

// NewReleaseSource returns a ReleaseSource pointed at the production repo.
func NewReleaseSource() *ReleaseSource {
	return &ReleaseSource{}
}

func (s *ReleaseSource) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (s *ReleaseSource) latestURL() string {
	if s.LatestURL != "" {
		return s.LatestURL
	}
	return DefaultLatestURL
}

func (s *ReleaseSource) downloadBase() string {
	if s.DownloadBaseURL != "" {
		return strings.TrimRight(s.DownloadBaseURL, "/")
	}
	return DefaultDownloadBaseURL
}

func (s *ReleaseSource) tagBase() string {
	if s.TagBaseURL != "" {
		return strings.TrimRight(s.TagBaseURL, "/")
	}
	return DefaultTagBaseURL
}

func (s *ReleaseSource) goos() string {
	if s.GOOS != "" {
		return s.GOOS
	}
	return runtime.GOOS
}

func (s *ReleaseSource) goarch() string {
	if s.GOARCH != "" {
		return s.GOARCH
	}
	return runtime.GOARCH
}

// ReleaseURL returns the release page for version.
func (s *ReleaseSource) ReleaseURL(version string) string {
	return s.tagBase() + "/v" + NormalizeVersion(version)
}

// ArchiveName returns the platform archive name for version.
func ArchiveName(version, goos, goarch string) string {
	return fmt.Sprintf("model-buddy_%s_%s_%s.tar.gz", NormalizeVersion(version), goos, goarch)
}

// Latest resolves the newest release. It issues HEAD on the latest-release URL
// with redirects disabled and parses the Location header
// (".../releases/tag/vX.Y.Z"). If the endpoint answers 200 OK instead, it
// falls back to a JSON GET reading tag_name / html_url.
func (s *ReleaseSource) Latest(ctx context.Context) (Release, error) {
	base := s.client()
	c := *base
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.latestURL(), nil)
	if err != nil {
		return Release{}, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	req.Header.Set("User-Agent", "model-buddy-updater")
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	_ = resp.Body.Close()

	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if loc == "" {
			return Release{}, fmt.Errorf("%w: redirect without Location header", ErrReleaseUnavailable)
		}
		u, err := req.URL.Parse(loc)
		if err != nil {
			return Release{}, fmt.Errorf("%w: bad Location %q", ErrReleaseUnavailable, loc)
		}
		return s.releaseFromTag(path.Base(strings.TrimRight(u.Path, "/")), u.String())
	case resp.StatusCode == http.StatusOK:
		return s.latestFromJSON(ctx, &c)
	default:
		return Release{}, fmt.Errorf("%w: latest release lookup returned HTTP %d", ErrReleaseUnavailable, resp.StatusCode)
	}
}

func (s *ReleaseSource) releaseFromTag(tag, locURL string) (Release, error) {
	v := NormalizeVersion(tag)
	if v == "" {
		return Release{}, fmt.Errorf("%w: latest release tag %q is not MAJOR.MINOR.PATCH", ErrReleaseUnavailable, tag)
	}
	if locURL == "" || !strings.Contains(locURL, "/tag/") {
		locURL = s.ReleaseURL(v)
	}
	return Release{Version: v, URL: locURL}, nil
}

func (s *ReleaseSource) latestFromJSON(ctx context.Context, c *http.Client) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.latestURL(), nil)
	if err != nil {
		return Release{}, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "model-buddy-updater")
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("%w: latest release lookup returned HTTP %d", ErrReleaseUnavailable, resp.StatusCode)
	}
	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Release{}, fmt.Errorf("%w: decode latest release: %v", ErrReleaseUnavailable, err)
	}
	return s.releaseFromTag(body.TagName, body.HTMLURL)
}

// Download fetches checksums.txt and the platform archive for version,
// verifies the archive's SHA-256, and returns the extracted model-buddy
// binary. Failures wrap ErrReleaseUnavailable.
func (s *ReleaseSource) Download(ctx context.Context, version string) ([]byte, error) {
	v := NormalizeVersion(version)
	if v == "" {
		return nil, fmt.Errorf("%w: invalid version %q", ErrReleaseUnavailable, version)
	}
	archive := ArchiveName(v, s.goos(), s.goarch())
	base := s.downloadBase() + "/v" + v + "/"

	sums, err := s.fetch(ctx, base+"checksums.txt", maxChecksumsSize)
	if err != nil {
		return nil, err
	}
	want, err := ChecksumFor(sums, archive)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	data, err := s.fetch(ctx, base+archive, maxArchiveSize)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, want) {
		return nil, fmt.Errorf("%w: checksum mismatch for %s (want %s, got %s)", ErrReleaseUnavailable, archive, want, got)
	}
	bin, err := ExtractBinary(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	return bin, nil
}

func (s *ReleaseSource) fetch(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	if _, err := url.Parse(rawURL); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	req.Header.Set("User-Agent", "model-buddy-updater")
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrReleaseUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: GET %s returned HTTP %d", ErrReleaseUnavailable, rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read %s: %v", ErrReleaseUnavailable, rawURL, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrReleaseUnavailable, rawURL, limit)
	}
	return data, nil
}

// ChecksumFor finds the SHA-256 for name in "<sha256>  <name>" checksums text.
func ChecksumFor(checksums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(checksums)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		if strings.TrimPrefix(fields[1], "*") == name {
			if len(fields[0]) != 64 {
				return "", fmt.Errorf("malformed checksum for %s", name)
			}
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum entry for %s", name)
}

// ExtractBinary returns the contents of the regular file named "model-buddy"
// from a gzip-compressed tarball.
func ExtractBinary(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(strings.NewReader(string(archive)))
	if err != nil {
		return nil, fmt.Errorf("open gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("archive does not contain a %s binary", binaryName)
		}
		if err != nil {
			return nil, fmt.Errorf("read tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || path.Base(hdr.Name) != binaryName {
			continue
		}
		if hdr.Size > maxBinarySize {
			return nil, fmt.Errorf("%s binary too large (%d bytes)", binaryName, hdr.Size)
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxBinarySize+1))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", binaryName, err)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("%s binary is empty", binaryName)
		}
		return data, nil
	}
}
