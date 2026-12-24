package cmd

import (
	"errors"
	"testing"

	"github.com/apppackio/apppack/app"
	"github.com/apppackio/apppack/stacks"
	"github.com/aws/aws-sdk-go-v2/aws"
	codebuildtypes "github.com/aws/aws-sdk-go-v2/service/codebuild/types"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHasModifiableFlags(t *testing.T) {
	tests := []struct {
		name     string
		provided map[string]bool
		want     bool
	}{
		{"none", map[string]bool{}, false},
		{"arch only", map[string]bool{"arch": true}, true},
		{"branch", map[string]bool{"branch": true}, true},
		{"unrelated", map[string]bool{"check": true}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasModifiableFlags(tt.provided); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// rebuildFakes records calls made through the rebuild seams.
type rebuildFakes struct {
	inits      int
	starts     int
	polled     []int
	initErr    error
	startErr   error
	buildNum   int32
	applyCalls int
	applyErr   error
}

// installRebuildFakes swaps the package-level seams for fakes, restoring them on cleanup.
// Tests using it must not call t.Parallel().
func installRebuildFakes(t *testing.T, f *rebuildFakes) {
	t.Helper()

	origApply, origInit, origStart, origPoll := applyModifyFn, initApp, startBuild, pollBuild

	t.Cleanup(func() {
		applyModifyFn, initApp, startBuild, pollBuild = origApply, origInit, origStart, origPoll
	})

	applyModifyFn = func(aws.Config, stacks.Stack, string) (bool, error) {
		f.applyCalls++

		return false, f.applyErr
	}
	initApp = func(string, bool, int) (*app.App, error) {
		f.inits++
		if f.initErr != nil {
			return nil, f.initErr
		}

		return &app.App{}, nil
	}
	startBuild = func(*app.App) (*codebuildtypes.Build, error) {
		f.starts++
		if f.startErr != nil {
			return nil, f.startErr
		}

		return &codebuildtypes.Build{BuildNumber: aws.Int64(int64(f.buildNum))}, nil
	}
	pollBuild = func(_ *app.App, n, _ int) (*app.BuildStatus, error) {
		f.polled = append(f.polled, n)

		return &app.BuildStatus{BuildNumber: n}, nil
	}
}

func newArchStack(pipeline bool, arch string) *stacks.AppStack {
	params := stacks.DefaultAppStackParameters
	params.Architecture = arch

	return &stacks.AppStack{Parameters: &params, Pipeline: pipeline}
}

func TestAfterArchitectureChange(t *testing.T) {
	t.Run("pipeline starts no build", func(t *testing.T) {
		f := &rebuildFakes{}
		installRebuildFakes(t, f)

		require.NoError(t, afterArchitectureChange(newArchStack(true, stacks.ArchARM64), "mypipe"))
		assert.Zero(t, f.inits)
		assert.Zero(t, f.starts)
		assert.Empty(t, f.polled)
	})

	t.Run("app starts one build and polls its number", func(t *testing.T) {
		f := &rebuildFakes{buildNum: 42}
		installRebuildFakes(t, f)

		require.NoError(t, afterArchitectureChange(newArchStack(false, stacks.ArchARM64), "myapp"))
		assert.Equal(t, 1, f.inits)
		assert.Equal(t, 1, f.starts)
		assert.Equal(t, []int{42}, f.polled)
	})

	t.Run("init error is wrapped", func(t *testing.T) {
		boom := errors.New("boom")
		f := &rebuildFakes{initErr: boom}
		installRebuildFakes(t, f)

		err := afterArchitectureChange(newArchStack(false, stacks.ArchARM64), "myapp")
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "starting rebuild for new architecture")
		assert.Zero(t, f.starts)
		assert.Empty(t, f.polled)
	})

	t.Run("start build error is wrapped", func(t *testing.T) {
		boom := errors.New("boom")
		f := &rebuildFakes{startErr: boom}
		installRebuildFakes(t, f)

		err := afterArchitectureChange(newArchStack(false, stacks.ArchARM64), "myapp")
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "starting rebuild for new architecture")
		assert.Equal(t, 1, f.starts)
		assert.Empty(t, f.polled)
	})
}

func TestModifyAppStackRebuild(t *testing.T) {
	tests := []struct {
		name       string
		oldArch    string
		flagArch   string
		applyErr   error
		wantStarts int
		wantErr    bool
	}{
		{"same arch does not rebuild", stacks.ArchX86, stacks.ArchX86, nil, 0, false},
		{"changed arch rebuilds", stacks.ArchX86, stacks.ArchARM64, nil, 1, false},
		{"failed update does not rebuild", stacks.ArchX86, stacks.ArchARM64, errors.New("update failed"), 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &rebuildFakes{buildNum: 7, applyErr: tt.applyErr}
			installRebuildFakes(t, f)

			flags := pflag.NewFlagSet("modify", pflag.ContinueOnError)
			flags.String("arch", "", "")
			require.NoError(t, flags.Set("arch", tt.flagArch))

			err := modifyAppStack(aws.Config{}, newArchStack(false, tt.oldArch), "myapp", flags)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}

			assert.Equal(t, 1, f.applyCalls)
			assert.Equal(t, tt.wantStarts, f.starts)
			assert.Len(t, f.polled, tt.wantStarts)
		})
	}
}
