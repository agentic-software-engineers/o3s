package config_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A feature's declaration of a token's rights lands in the settings with the rights the feature needs under its id, and
// a second feature that needs the same token adds its own beside them.
func TestNeedRightsKeepsWhatEachFeatureNeeds(t *testing.T) {
	var c config.Config
	spec := config.RightsSpec{Name: fixture.Secret, Need: []string{fixture.OtherRight, fixture.Right}, Read: fixture.RightsRead, Header: fixture.RightsHeader, Link: fixture.RightsLink}

	first := c.NeedRights(fixture.Feature, spec)
	second := c.NeedRights(fixture.OtherFeature, config.RightsSpec{Name: fixture.Secret, Need: []string{fixture.Right}, Read: fixture.RightsRead, Header: fixture.RightsHeader, Link: fixture.RightsLink})

	// Stop when either feature is turned away
	if first != nil || second != nil {
		t.Fatalf("NeedRights() = %v, %v", first, second)
	}
	want := []config.Rights{{Name: fixture.Secret, Read: fixture.RightsRead, Header: fixture.RightsHeader, Link: fixture.RightsLink, Need: map[string][]string{fixture.Feature: {fixture.Right, fixture.OtherRight}, fixture.OtherFeature: {fixture.Right}}}}
	// Report the declarations the settings hold
	if diff := cmp.Diff(want, c.Rights); diff != "" {
		t.Errorf("Rights (-want +got):\n%s", diff)
	}
	// Require the rights every feature needs, each once
	if got := c.Rights[0].Needed(); !cmp.Equal(got, []string{fixture.Right, fixture.OtherRight}) {
		t.Errorf("Needed() = %q, want %q", got, []string{fixture.Right, fixture.OtherRight})
	}
}

// A declaration that breaks a rule of its fields, or reads a token another feature reads elsewhere, is turned away.
func TestNeedRightsTurnsAwayADeclarationOutsideTheRules(t *testing.T) {
	for name, spec := range map[string]config.RightsSpec{
		"lowercase name":         {Name: "example_token", Need: []string{fixture.Right}},
		"read over plain HTTP":   {Name: fixture.Secret, Read: "http://" + fixture.Host + "/user", Header: fixture.RightsHeader},
		"read with a query":      {Name: fixture.Secret, Read: fixture.RightsRead + "?page=1", Header: fixture.RightsHeader},
		"read without a header":  {Name: fixture.Secret, Read: fixture.RightsRead},
		"header without a read":  {Name: fixture.Secret, Header: fixture.RightsHeader},
		"header outside a token": {Name: fixture.Secret, Read: fixture.RightsRead, Header: "X OAuth"},
		"link over plain HTTP":   {Name: fixture.Secret, Link: "http://" + fixture.Host + "/settings"},
		"empty right":            {Name: fixture.Secret, Need: []string{""}},
		"other read, one token":  {Name: fixture.OtherSecret, Read: "https://" + fixture.OtherHost + "/user", Header: fixture.RightsHeader},
	} {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			_ = c.NeedRights(fixture.OtherFeature, config.RightsSpec{Name: fixture.OtherSecret, Read: fixture.RightsRead, Header: fixture.RightsHeader})

			err := c.NeedRights(fixture.Feature, spec)

			// Require the declaration turned away as invalid
			if !errors.Is(err, config.ErrInvalid) {
				t.Errorf("NeedRights(%+v) = %v, want ErrInvalid", spec, err)
			}
		})
	}
}

// Releasing a feature takes its needs off every declaration and drops a declaration no feature needs any longer.
func TestReleaseDropsRightsLeftUndeclared(t *testing.T) {
	var c config.Config
	_ = c.NeedRights(fixture.Feature, config.RightsSpec{Name: fixture.Secret, Need: []string{fixture.Right}})
	_ = c.NeedRights(fixture.Feature, config.RightsSpec{Name: fixture.SignIn, Need: []string{fixture.Right}})
	_ = c.NeedRights(fixture.OtherFeature, config.RightsSpec{Name: fixture.SignIn, Need: []string{fixture.OtherRight}})

	c.Release(fixture.Feature)

	want := []config.Rights{{Name: fixture.SignIn, Need: map[string][]string{fixture.OtherFeature: {fixture.OtherRight}}}}
	// Report the declarations left
	if diff := cmp.Diff(want, c.Rights); diff != "" {
		t.Errorf("Rights (-want +got):\n%s", diff)
	}
}
