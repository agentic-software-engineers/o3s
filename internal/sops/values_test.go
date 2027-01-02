package sops_test

import (
	"context"
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// opener hands back a decrypted document, and records the key it opened it with.
type opener struct {
	sops.Tool
	plain    string
	identity string
}

// Decrypt records the key and hands back the document.
func (o *opener) Decrypt(_ context.Context, _ string, _ []byte, identity string) ([]byte, error) {
	o.identity = identity
	return []byte(o.plain), nil
}

// A file opens with the key its name gives, into its top-level values by name.
func TestValuesDecryptOpensWithTheNamedKey(t *testing.T) {
	dir := t.TempDir()
	_, _ = agekey.Create(dir, fixture.AgeKey)
	identity, _ := agekey.Identity(dir, fixture.AgeKey)
	o := &opener{plain: `{"` + fixture.Secret + `":"` + fixture.SecretValue + `"}`}

	got, err := sops.Values{Tool: o, Keys: dir}.Decrypt(t.Context(), fixture.AgeKey, fixture.SecretsFile, []byte(fixture.Message))

	// Require the value and the named key
	if err != nil || got[fixture.Secret] != fixture.SecretValue || identity == "" || o.identity != identity {
		t.Errorf("Decrypt() = %v, %v, opened with the named key %t", got, err, o.identity == identity)
	}
}

// A key the home lacks is turned away before SOPS runs.
func TestValuesDecryptTurnsAwayAnUnknownKey(t *testing.T) {
	o := &opener{}

	_, err := sops.Values{Tool: o, Keys: t.TempDir()}.Decrypt(t.Context(), fixture.AgeKey, fixture.SecretsFile, []byte(fixture.Message))

	// Require the unknown key and no run
	if !errors.Is(err, agekey.ErrUnknown) || o.identity != "" {
		t.Errorf("Decrypt() = %v, opened with %q, want ErrUnknown and no run", err, o.identity)
	}
}

// A value that holds no text is turned away, since a job takes every value as text.
func TestValuesDecryptTurnsAwayANestedValue(t *testing.T) {
	dir := t.TempDir()
	_, _ = agekey.Create(dir, fixture.AgeKey)
	o := &opener{plain: `{"` + fixture.Secret + `":{"nested":true}}`}

	_, err := sops.Values{Tool: o, Keys: dir}.Decrypt(t.Context(), fixture.AgeKey, fixture.SecretsFile, []byte(fixture.Message))

	// Require the format's refusal
	if !errors.Is(err, sops.ErrFormat) {
		t.Errorf("Decrypt() = %v, want ErrFormat", err)
	}
}
