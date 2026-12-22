package need_test

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/need"
)

// A list of needs answers with its first missing need's error, and with none where every need is met.
func TestMissingNamesTheFirstNeedTheMachineLacks(t *testing.T) {
	first, second := errors.New("first"), errors.New("second")
	cases := []struct {
		name  string
		needs []need.Need
		want  error
	}{
		{"none", nil, nil},
		{"met", []need.Need{{Name: "a", Met: true}, {Name: "b", Met: true}}, nil},
		{"one missing", []need.Need{{Name: "a", Met: true}, {Name: "b", Err: second}}, second},
		{"two missing", []need.Need{{Name: "a", Err: first}, {Name: "b", Err: second}}, first},
	}
	// Check every list of needs
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Require the first missing need's error
			if got := need.Missing(c.needs); !errors.Is(got, c.want) || (got == nil) != (c.want == nil) {
				t.Errorf("Missing = %v, want %v", got, c.want)
			}
		})
	}
}
