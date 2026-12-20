package cmd

import "testing"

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
