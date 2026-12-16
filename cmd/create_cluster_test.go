package cmd

import (
	"testing"

	"github.com/apppackio/apppack/stacks"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clusterTestStacks() map[string]func() stacks.Stack {
	return map[string]func() stacks.Stack{
		"database": func() stacks.Stack {
			p := stacks.DefaultDatabaseStackParameters
			return &stacks.DatabaseStack{Parameters: &p}
		},
		"redis": func() stacks.Stack {
			p := stacks.DefaultRedisStackParameters
			return &stacks.RedisStack{Parameters: &p}
		},
		"app": func() stacks.Stack {
			p := stacks.DefaultAppStackParameters
			return &stacks.AppStack{Parameters: &p}
		},
	}
}

func TestResolveCluster(t *testing.T) {
	for name, newStack := range clusterTestStacks() {
		for _, tc := range []struct {
			desc           string
			args           []string
			nonInteractive bool
			want           string
		}{
			{"non-interactive default", nil, true, "apppack"},
			{"non-interactive explicit", []string{"--cluster", "prod"}, true, "prod"},
			{"interactive explicit", []string{"--cluster", "prod"}, false, "prod"},
			{"interactive unset is left for the prompt", nil, false, ""},
		} {
			t.Run(name+"/"+tc.desc, func(t *testing.T) {
				fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
				fs.String("cluster", "apppack", "")
				require.NoError(t, fs.Parse(tc.args))

				stack := newStack()
				require.NoError(t, stack.UpdateFromFlags(fs))
				require.NoError(t, resolveCluster(stack, fs, tc.nonInteractive))

				namer, ok := stack.(interface{ ClusterName() string })
				require.True(t, ok)
				assert.Equal(t, tc.want, namer.ClusterName())
			})
		}
	}
}

func TestRequireClusterName(t *testing.T) {
	for name, newStack := range clusterTestStacks() {
		t.Run(name+"/empty", func(t *testing.T) {
			assert.Error(t, requireClusterName(newStack()))
		})
	}
}
