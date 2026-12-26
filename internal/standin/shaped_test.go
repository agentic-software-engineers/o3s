package standin_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// A JWT's stand-in keeps the token's header and claims, so a tool reads them, and carries a stand-in as its signature.
func TestAShapedStandInOfAJWTKeepsItsClaims(t *testing.T) {
	got, err := standin.Shaped(fixture.SignedToken)

	// Stop when the stand-in fails to draw
	if err != nil {
		t.Fatalf("Shaped() = %v", err)
	}
	signature := strings.TrimPrefix(got, fixture.SignedTokenParts)
	// Require the header and the claims kept and a stand-in in place of the signature
	if !strings.HasPrefix(got, fixture.SignedTokenParts) || !standin.Is(signature) {
		t.Errorf("Shaped(JWT) = %q, want %s<stand-in>", got, fixture.SignedTokenParts)
	}
}

// A token whose first segments name its kind keeps them, and its stand-in reaches at least the token's length.
func TestAShapedStandInKeepsATokensPrefixAndLength(t *testing.T) {
	got, err := standin.Shaped(fixture.PrefixedToken)

	// Stop when the stand-in fails to draw
	if err != nil {
		t.Fatalf("Shaped() = %v", err)
	}
	// Require the prefix kept, the length reached and the real body gone
	if !strings.HasPrefix(got, fixture.TokenPrefix) || len(got) < len(fixture.PrefixedToken) || strings.Contains(got, "Ab3_") {
		t.Errorf("Shaped(prefixed) = %q, want %s<stand-in> of length %d or more", got, fixture.TokenPrefix, len(fixture.PrefixedToken))
	}
}

// A token whose first segment reads as random, or runs past a kind's short name, keeps none of it in its stand-in.
func TestAShapedStandInKeepsNoRandomSegmentAsAKind(t *testing.T) {
	tests := map[string]string{
		"letters after digits": fixture.RandomToken,
		"a long segment":       fixture.LongSegmentToken,
	}
	// Shape a stand-in for every token
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := standin.Shaped(token)

			first, _, _ := strings.Cut(token, "-")
			// Require a plain stand-in that keeps nothing of the token
			if err != nil || !strings.HasPrefix(got, "o3s-") || strings.Contains(got, first) || !standin.Is(got) {
				t.Errorf("Shaped(%q) = %q, %v, want a plain stand-in", token, got, err)
			}
		})
	}
}

// A token without a kind in front takes a plain stand-in, grown to the token's length.
func TestAShapedStandInOfAPlainTokenReachesItsLength(t *testing.T) {
	token := strings.Repeat("Zq9", 40)

	got, err := standin.Shaped(token)

	// Stop when the stand-in fails to draw
	if err != nil {
		t.Fatalf("Shaped() = %v", err)
	}
	// Require a value that starts as a stand-in and reaches the token's length
	if !strings.HasPrefix(got, "o3s-") || len(got) < len(token) {
		t.Errorf("Shaped(plain) = %q, want a stand-in of length %d or more", got, len(token))
	}
}

// Every shaped stand-in reads as a stand-in, so the cage's helpers tell it apart from a real token by its shape.
func TestEveryShapedStandInReadsAsAStandIn(t *testing.T) {
	tokens := map[string]string{
		"a JWT":         fixture.SignedToken,
		"a prefixed":    fixture.PrefixedToken,
		"a plain":       strings.Repeat("Zq9", 40),
		"a short plain": fixture.ExchangedToken,
	}
	// Shape a stand-in for every kind of token
	for name, token := range tokens {
		t.Run(name, func(t *testing.T) {
			got, _ := standin.Shaped(token)

			ok := standin.Is(got)

			// Require the stand-in to read as one
			if !ok {
				t.Errorf("Is(Shaped(%q) = %q) = false", token, got)
			}
		})
	}
}

// Two stand-ins shaped from one token differ, so each answer's tokens keep stand-ins of their own.
func TestTwoShapedStandInsDiffer(t *testing.T) {
	first, _ := standin.Shaped(fixture.SignedToken)

	second, _ := standin.Shaped(fixture.SignedToken)

	// Require a fresh value each time
	if first == second {
		t.Errorf("Shaped() twice = %q", first)
	}
}

// A real token in any of the shapes reads as none, so the cage's helpers turn it away.
func TestARealTokenReadsAsNoStandIn(t *testing.T) {
	tokens := map[string]string{
		"a JWT":                      fixture.SignedToken,
		"a prefixed":                 fixture.PrefixedToken,
		"a JWT signed by its claims": fixture.SignedTokenParts + "o3s-00112233",
		"a prefix in capitals":       "EX-" + fixture.StandIn,
	}
	// Read every real token on its own
	for name, token := range tokens {
		t.Run(name, func(t *testing.T) {
			got := standin.Is(token)

			// Require the real token to read as none
			if got {
				t.Errorf("Is(%q) = true", token)
			}
		})
	}
}

// Every stand-in a text holds is found by the core that names it, so the proxy looks each one up.
func TestFindNamesEveryStandInATextHolds(t *testing.T) {
	jwt, _ := standin.Shaped(fixture.SignedToken)
	prefixed, _ := standin.Shaped(fixture.PrefixedToken)
	text := "Bearer " + jwt + ", key=" + prefixed + "; plain " + fixture.TokenValue

	got := standin.Find(text)

	want := []string{standin.Core(jwt), standin.Core(prefixed)}
	// Require the core of each stand-in, in the order the text holds them
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("Find() = %q, want %q", got, want)
	}
}

// A JWT's stand-in given an end carries it as its exp claim and keeps every other claim, so a tool sees a token that
// lasts while the host refreshes the real one.
func TestAShapedStandInOfAJWTCarriesTheEndItIsGiven(t *testing.T) {
	got, err := standin.ShapedUntil(fixture.SignedToken, fixture.FarAhead)

	// Stop when the stand-in fails to draw
	if err != nil {
		t.Fatalf("ShapedUntil() = %v", err)
	}
	parts := strings.Split(got, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(payload, &claims)
	// Require the end as exp beside the token's own claims, with the header kept
	if len(parts) != 3 || claims["exp"] != float64(fixture.FarAhead.Unix()) || claims["sub"] != "example" || parts[0] != strings.Split(fixture.SignedToken, ".")[0] {
		t.Errorf("ShapedUntil(JWT) = %q with claims %v, want exp %d and sub example", got, claims, fixture.FarAhead.Unix())
	}
}
