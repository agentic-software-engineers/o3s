package standin_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// A new stand-in takes the one shape a stand-in reads as, and two new ones differ.
func TestANewStandInTakesItsShape(t *testing.T) {
	first, err := standin.New()
	second, _ := standin.New()

	// Require the shape and a fresh value each time
	if err != nil || !standin.Is(first) || first == second {
		t.Errorf("New = %q, %v, then %q, want two values in the stand-in's shape", first, err, second)
	}
}

// A value reads as a stand-in in the exact shape alone.
func TestAValueReadsAsAStandInInItsShapeAlone(t *testing.T) {
	tests := map[string]struct {
		value string
		want  bool
	}{
		"a stand-in":             {fixture.StandIn, true},
		"the home's marker":      {fixture.Marker, false},
		"a real token":           {fixture.TokenValue, false},
		"upper-case hex":         {"o3s-00112233445566778899AABBCCDDEEFF00112233445566778899aabbccddeeff", false},
		"a stand-in with a tail": {fixture.StandIn + "0", false},
	}
	// Read each value on its own
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			got := standin.Is(tt.value)

			// Require the shape alone to read as a stand-in
			if got != tt.want {
				t.Errorf("Is(%q) = %t, want %t", tt.value, got, tt.want)
			}
		})
	}
}
