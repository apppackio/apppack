package version

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-version"
)

var (
	BuildDate   = time.Now().String()
	Version     = "<version>"
	Commit      = "<commit>"
	Environment = "development"
)

// This code is largely cherry-picked from https://github.com/cli/cli/blob/82927b0cc2a831adda22b0a7bf43938bd15e1126/internal/update/update.go
// It is licensed under the MIT license https://github.com/cli/cli/blob/82927b0cc2a831adda22b0a7bf43938bd15e1126/LICENSE

var gitDescribeSuffixRE = regexp.MustCompile(`\d+-\d+-g[a-f0-9]{8}$`)

// ReleaseInfo stores information about a release
type ReleaseInfo struct {
	Version     string    `json:"tag_name"`
	URL         string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
}

type StateEntry struct {
	CheckedForUpdateAt time.Time   `yaml:"checked_for_update_at"`
	LatestRelease      ReleaseInfo `yaml:"latest_release"`
}

// CheckForUpdate reports a release newer than currentVersion, if there is one.
//
// GitHub is asked at most once every 24 hours; the answer is cached in
// stateFilePath. In between, the cached answer is still compared against
// currentVersion, so the result is the same on every run until the user
// upgrades. If a check is due but the request fails (for example, it is
// cancelled because the command finished first), the previous cached answer
// is used and the request error is returned alongside it for logging.
func CheckForUpdate(ctx context.Context, client *http.Client, stateFilePath, repo, currentVersion string) (*ReleaseInfo, error) {
	stateEntry, _ := getStateEntry(stateFilePath)

	var checkErr error

	if stateEntry == nil || time.Since(stateEntry.CheckedForUpdateAt).Hours() >= 24 {
		releaseInfo, err := GetLatestReleaseInfo(ctx, client, repo)
		if err != nil {
			if stateEntry == nil {
				return nil, err
			}

			checkErr = err
		} else {
			stateEntry = &StateEntry{CheckedForUpdateAt: time.Now(), LatestRelease: *releaseInfo}
			checkErr = setStateEntry(stateFilePath, stateEntry.CheckedForUpdateAt, *releaseInfo)
		}
	}

	if VersionGreaterThan(stateEntry.LatestRelease.Version, currentVersion) {
		latest := stateEntry.LatestRelease

		return &latest, checkErr
	}

	return nil, checkErr
}

// GetLatestReleaseInfo fetches the latest release information from GitHub.
func GetLatestReleaseInfo(ctx context.Context, client *http.Client, repo string) (*ReleaseInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo), http.NoBody)
	if err != nil {
		return nil, err
	}

	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	defer func() {
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
	}()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP %d", res.StatusCode)
	}

	dec := json.NewDecoder(res.Body)

	var latestRelease ReleaseInfo

	if err := dec.Decode(&latestRelease); err != nil {
		return nil, err
	}

	return &latestRelease, nil
}

func getStateEntry(stateFilePath string) (*StateEntry, error) {
	// #nosec G304 -- stateFilePath is the CLI's own state file location
	content, err := os.ReadFile(stateFilePath)
	if err != nil {
		return nil, err
	}

	var stateEntry StateEntry

	err = json.Unmarshal(content, &stateEntry)
	if err != nil {
		return nil, err
	}

	return &stateEntry, nil
}

func setStateEntry(stateFilePath string, t time.Time, r ReleaseInfo) error {
	data := StateEntry{CheckedForUpdateAt: t, LatestRelease: r}

	content, err := json.Marshal(data)
	if err != nil {
		return err
	}

	err = os.MkdirAll(filepath.Dir(stateFilePath), 0o750)
	if err != nil {
		return err
	}

	err = os.WriteFile(stateFilePath, content, 0o600)

	return err
}

// VersionGreaterThan returns true if version v is greater than version w.
func VersionGreaterThan(v, w string) bool {
	w = gitDescribeSuffixRE.ReplaceAllStringFunc(w, func(m string) string {
		idx := strings.IndexRune(m, '-')
		n, _ := strconv.Atoi(m[0:idx])

		return fmt.Sprintf("%d-pre.0", n+1)
	})

	vv, ve := version.NewVersion(v)
	vw, we := version.NewVersion(w)

	return ve == nil && we == nil && vv.GreaterThan(vw)
}
