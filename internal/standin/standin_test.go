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
		"a secret's marker":      {fixture.SecretMarker, true},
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

// Each secret of a home has a marker of its own, which the home's key yields again and again.
func TestEachSecretHasAMarkerOfItsOwn(t *testing.T) {
	first := standin.Marker(fixture.MarkerKey, fixture.Secret)
	again := standin.Marker(fixture.MarkerKey, fixture.Secret)
	other := standin.Marker(fixture.MarkerKey, fixture.OtherSecret)

	// Require the same marker for the same secret, another one for another secret, both in a stand-in's shape
	if first != fixture.SecretMarker || again != first || other != fixture.OtherSecretMarker || !standin.Is(first) {
		t.Errorf("Marker = %q, %q, %q, want %q twice, then %q", first, again, other, fixture.SecretMarker, fixture.OtherSecretMarker)
	}
}

// Another home's key yields other markers for the same secret.
func TestAnotherKeyYieldsAnotherMarker(t *testing.T) {
	key, err := standin.NewKey()

	got := standin.Marker(key, fixture.Secret)

	// Require a fresh key whose marker differs from the fixture home's
	if err != nil || key == fixture.MarkerKey || got == fixture.SecretMarker {
		t.Errorf("NewKey = %q, %v, Marker = %q, want a fresh key with a marker of its own", key, err, got)
	}
}

// A value reads as a secret's marker in the bare core alone, so a shaped stand-in never reads as one.
func TestAValueReadsAsAMarkerAsABareCoreAlone(t *testing.T) {
	tests := map[string]struct {
		value string
		want  bool
	}{
		"a secret's marker":        {fixture.SecretMarker, true},
		"a stand-in of a kind":     {"kind_" + fixture.SecretMarker, false},
		"a stand-in of a JWT":      {fixture.SignedTokenParts + fixture.SecretMarker, false},
		"a stand-in grown on":      {fixture.SecretMarker + "-00", false},
		"a marker with a space":    {fixture.SecretMarker + " ", false},
		"a real token":             {fixture.TokenValue, false},
		"the key a marker is from": {fixture.MarkerKey, false},
	}
	// Read each value on its own
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			got := standin.IsMarker(tt.value)

			// Require the bare core alone to read as a marker
			if got != tt.want {
				t.Errorf("IsMarker(%q) = %t, want %t", tt.value, got, tt.want)
			}
		})
	}
}
