package version_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/apppackio/apppack/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This code is largely cherry-picked from https://github.com/cli/cli/blob/82927b0cc2a831adda22b0a7bf43938bd15e1126/internal/update/update_test.go
// It is licensed under the MIT license https://github.com/cli/cli/blob/82927b0cc2a831adda22b0a7bf43938bd15e1126/LICENSE

// stubTripper serves a canned response to every request and records what it was asked for.
type stubTripper struct {
	body     string
	requests []*http.Request
}

func (s *stubTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	s.requests = append(s.requests, req)

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(s.body)),
		Request:    req,
	}, nil
}

func TestCheckForUpdate(t *testing.T) {
	scenarios := []struct {
		Name           string
		CurrentVersion string
		LatestVersion  string
		LatestURL      string
		ExpectsResult  bool
	}{
		{
			Name:           "latest is newer",
			CurrentVersion: "v0.0.1",
			LatestVersion:  "v1.0.0",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  true,
		},
		{
			Name:           "current is prerelease",
			CurrentVersion: "v1.0.0-pre.1",
			LatestVersion:  "v1.0.0",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  true,
		},
		{
			Name:           "current is built from source",
			CurrentVersion: "v1.2.3-123-gdeadbeef",
			LatestVersion:  "v1.2.3",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  false,
		},
		{
			Name:           "current is built from source after a prerelease",
			CurrentVersion: "v1.2.3-rc.1-123-gdeadbeef",
			LatestVersion:  "v1.2.3",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  true,
		},
		{
			Name:           "latest is newer than version build from source",
			CurrentVersion: "v1.2.3-123-gdeadbeef",
			LatestVersion:  "v1.2.4",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  true,
		},
		{
			Name:           "latest is current",
			CurrentVersion: "v1.0.0",
			LatestVersion:  "v1.0.0",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  false,
		},
		{
			Name:           "latest is older",
			CurrentVersion: "v0.10.0-pre.1",
			LatestVersion:  "v0.9.0",
			LatestURL:      "https://www.spacejam.com/archive/spacejam/movie/jam.htm",
			ExpectsResult:  false,
		},
	}

	for _, s := range scenarios {
		t.Run(s.Name, func(t *testing.T) {
			tripper := &stubTripper{body: fmt.Sprintf(`{
				"tag_name": "%s",
				"html_url": "%s"
			}`, s.LatestVersion, s.LatestURL)}
			httpClient := &http.Client{Transport: tripper}

			rel, err := version.CheckForUpdate(context.Background(), httpClient, tempFilePath(), "OWNER/REPO", s.CurrentVersion)
			if err != nil {
				t.Fatal(err)
			}

			if len(tripper.requests) != 1 {
				t.Fatalf("expected 1 HTTP request, got %d", len(tripper.requests))
			}

			if method := tripper.requests[0].Method; method != http.MethodGet {
				t.Errorf("HTTP method: %q", method)
			}

			requestPath := tripper.requests[0].URL.Path
			if requestPath != "/repos/OWNER/REPO/releases/latest" {
				t.Errorf("HTTP path: %q", requestPath)
			}

			if !s.ExpectsResult {
				if rel != nil {
					t.Fatal("expected no new release")
				}

				return
			}

			if rel == nil {
				t.Fatal("expected to report new release")
			}

			if rel.Version != s.LatestVersion {
				t.Errorf("Version: %q", rel.Version)
			}

			if rel.URL != s.LatestURL {
				t.Errorf("URL: %q", rel.URL)
			}
		})
	}
}

func tempFilePath() string {
	file, err := os.CreateTemp("", "")
	if err != nil {
		log.Fatal(err)
	}

	_ = os.Remove(file.Name())

	return file.Name()
}

// failingTripper fails every request, like a cancelled or offline check.
type failingTripper struct{ requests int }

func (f *failingTripper) RoundTrip(_ *http.Request) (*http.Response, error) {
	f.requests++

	return nil, context.Canceled
}

func writeState(t *testing.T, checkedAt time.Time, latest string) string {
	t.Helper()

	path := tempFilePath()
	content, err := json.Marshal(version.StateEntry{
		CheckedForUpdateAt: checkedAt,
		LatestRelease:      version.ReleaseInfo{Version: latest, URL: "https://example.com/" + latest},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, content, 0o600))

	return path
}

func TestCheckForUpdateCache(t *testing.T) {
	fresh := time.Now().Add(-time.Hour)
	stale := time.Now().Add(-48 * time.Hour)

	tests := []struct {
		name         string
		checkedAt    *time.Time // nil: no state file
		cached       string
		current      string
		fetchFails   bool
		wantRelease  string // "" means no release reported
		wantRequests int
		wantErr      bool
	}{
		{name: "fresh cache, newer release: reported on every run without a request", checkedAt: &fresh, cached: "v4.10.1", current: "4.8.4", wantRelease: "v4.10.1", wantRequests: 0},
		{name: "fresh cache, already current: nothing", checkedAt: &fresh, cached: "v4.10.1", current: "4.10.1", wantRequests: 0},
		{name: "stale cache, request fails: falls back to cached release", checkedAt: &stale, cached: "v4.10.1", current: "4.8.4", fetchFails: true, wantRelease: "v4.10.1", wantRequests: 1, wantErr: true},
		{name: "stale cache, request fails, already current: nothing", checkedAt: &stale, cached: "v4.10.1", current: "4.10.1", fetchFails: true, wantRequests: 1, wantErr: true},
		{name: "no cache, request fails: nothing", current: "4.8.4", fetchFails: true, wantRequests: 1, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tempFilePath()
			if tt.checkedAt != nil {
				path = writeState(t, *tt.checkedAt, tt.cached)
			}

			var (
				client   *http.Client
				requests func() int
			)

			if tt.fetchFails {
				ft := &failingTripper{}
				client = &http.Client{Transport: ft}
				requests = func() int { return ft.requests }
			} else {
				st := &stubTripper{body: `{"tag_name": "v9.9.9", "html_url": "https://example.com"}`}
				client = &http.Client{Transport: st}
				requests = func() int { return len(st.requests) }
			}

			rel, err := version.CheckForUpdate(context.Background(), client, path, "OWNER/REPO", tt.current)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}

			assert.Equal(t, tt.wantRequests, requests())

			if tt.wantRelease == "" {
				assert.Nil(t, rel)

				return
			}

			require.NotNil(t, rel)
			assert.Equal(t, tt.wantRelease, rel.Version)
		})
	}
}
