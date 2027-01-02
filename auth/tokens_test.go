package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectAdminRole(t *testing.T) {
	prod := &AdminRole{AccountID: "111111111111", AccountAlias: "prod"}
	staging := &AdminRole{AccountID: "222222222222", AccountAlias: "staging"}
	unnamed := &AdminRole{AccountID: "333333333333"}
	dupe := &AdminRole{AccountID: "444444444444", AccountAlias: "prod"}

	tests := []struct {
		name      string
		roles     []*AdminRole
		idOrAlias string
		want      *AdminRole
		errHas    []string
		errHasNot []string
	}{
		{name: "match by alias", roles: []*AdminRole{prod, staging}, idOrAlias: "staging", want: staging},
		{name: "match by ID", roles: []*AdminRole{prod, staging}, idOrAlias: "111111111111", want: prod},
		{name: "single account, no flag", roles: []*AdminRole{prod}, want: prod},
		{
			name:      "unknown account lists all accounts",
			roles:     []*AdminRole{prod, staging, unnamed},
			idOrAlias: "nope",
			errHas:    []string{`account "nope" not found`, "111111111111 (prod)", "222222222222 (staging)", "\n  333333333333"},
		},
		{
			name:   "no flag with several accounts lists them",
			roles:  []*AdminRole{prod, staging},
			errHas: []string{"--account (-c)", "111111111111 (prod)", "222222222222 (staging)"},
		},
		{
			name:      "ambiguous alias lists only the matches",
			roles:     []*AdminRole{prod, staging, dupe},
			idOrAlias: "prod",
			errHas:    []string{"use the account ID", "111111111111 (prod)", "444444444444 (prod)"},
			errHasNot: []string{"staging"},
		},
		{
			name:      "no accounts at all",
			roles:     nil,
			idOrAlias: "prod",
			errHas:    []string{"don't have administrator access to any"},
			errHasNot: []string{"Accounts you can use"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectAdminRole(tt.roles, tt.idOrAlias)
			if tt.want != nil {
				require.NoError(t, err)
				assert.Same(t, tt.want, got)

				return
			}

			require.Error(t, err)
			assert.Nil(t, got)

			for _, s := range tt.errHas {
				assert.Contains(t, err.Error(), s)
			}

			for _, s := range tt.errHasNot {
				assert.NotContains(t, err.Error(), s)
			}
		})
	}
}
