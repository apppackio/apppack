package ui_test

import (
	"strings"
	"testing"

	"github.com/apppackio/apppack/ui"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlagsToStruct(t *testing.T) {
	t.Parallel()

	type TestStruct struct {
		Strsl []string `flag:"strsl"`
	}

	data := []string{"a", "b", "c"}
	s := TestStruct{}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.StringSlice("strsl", []string{}, "")

	err := fs.Parse([]string{
		"--strsl=" + strings.Join(data, ","),
	})
	if err != nil {
		t.Errorf("Error parsing flags: %s", err)
	}

	err = ui.FlagsToStruct(&s, fs)
	if err != nil {
		t.Errorf("Error converting struct to flags: %s", err)
	}

	if len(s.Strsl) != 3 {
		t.Errorf("Expected 3 strings in strsl, got %d", len(s.Strsl))
	}

	for i, v := range data {
		if s.Strsl[i] != v {
			t.Errorf("Expected %s in strsl, got %s", v, s.Strsl[i])
		}
	}
}

func TestApplyFlagDefaults(t *testing.T) {
	type params struct {
		ClusterStackName string `flag:"cluster;fmtString:apppack-cluster-%s"`
		Other            string `flag:"other"`
	}

	newFlags := func() *pflag.FlagSet {
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		fs.String("cluster", "apppack", "")
		fs.String("other", "dflt", "")

		return fs
	}

	t.Run("default applied when flag not set", func(t *testing.T) {
		p := &params{}
		fs := newFlags()
		require.NoError(t, fs.Parse(nil))
		require.NoError(t, ui.FlagsToStruct(p, fs))
		require.NoError(t, ui.ApplyFlagDefaults(p, fs, "cluster"))
		assert.Equal(t, "apppack-cluster-apppack", p.ClusterStackName)
		assert.Empty(t, p.Other, "unnamed flags are untouched")
	})

	t.Run("explicit flag wins", func(t *testing.T) {
		p := &params{}
		fs := newFlags()
		require.NoError(t, fs.Parse([]string{"--cluster", "prod"}))
		require.NoError(t, ui.FlagsToStruct(p, fs))
		require.NoError(t, ui.ApplyFlagDefaults(p, fs, "cluster"))
		assert.Equal(t, "apppack-cluster-prod", p.ClusterStackName)
	})
}
