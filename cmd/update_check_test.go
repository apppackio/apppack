package cmd

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/apppackio/apppack/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureStderr runs fn and returns what it wrote to os.Stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	require.NoError(t, err)

	orig := os.Stderr
	os.Stderr = w

	defer func() { os.Stderr = orig }()

	fn()

	require.NoError(t, w.Close())

	out, err := io.ReadAll(r)
	require.NoError(t, err)

	return string(out)
}

// resetUpdateCheck clears the package-level update check between tests.
// These tests must not run in parallel.
func resetUpdateCheck() {
	updateCheck.once = sync.Once{}
	updateCheck.cancel = nil
	updateCheck.result = nil
}

func TestFinishUpdateCheckWithoutStartIsNoop(t *testing.T) {
	resetUpdateCheck()
	t.Cleanup(resetUpdateCheck)

	out := captureStderr(t, finishUpdateCheck)
	assert.Empty(t, out)
}

func TestFinishUpdateCheckPrintsOnce(t *testing.T) {
	resetUpdateCheck()
	t.Cleanup(resetUpdateCheck)

	result := make(chan *version.ReleaseInfo, 1)
	result <- &version.ReleaseInfo{Version: "v99.0.0", URL: "https://example.com/v99.0.0"}

	cancelled := false
	updateCheck.cancel = context.CancelFunc(func() { cancelled = true })
	updateCheck.result = result

	// checkErr and Execute can both reach finishUpdateCheck on an error exit.
	out := captureStderr(t, func() {
		finishUpdateCheck()
		finishUpdateCheck()
	})

	assert.True(t, cancelled, "background check should be cancelled")
	assert.Equal(t, 1, strings.Count(out, "A new release of apppack is available"))
	assert.Contains(t, out, "99.0.0")
	assert.Contains(t, out, "https://example.com/v99.0.0")
}

func TestFinishUpdateCheckNoReleaseIsSilent(t *testing.T) {
	resetUpdateCheck()
	t.Cleanup(resetUpdateCheck)

	result := make(chan *version.ReleaseInfo, 1)
	result <- nil

	updateCheck.cancel = func() {}
	updateCheck.result = result

	out := captureStderr(t, finishUpdateCheck)
	assert.Empty(t, out)
}
