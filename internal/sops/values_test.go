package sops_test

import (
	"context"
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// opener hands back a decrypted document, and records the key file it opened it with.
type opener struct {
	sops.Tool
	plain   string
	keyFile string
}

// Decrypt records the key file and hands back the document.
func (o *opener) Decrypt(_ context.Context, _ string, _ []byte, keyFile string) ([]byte, error) {
	o.keyFile = keyFile
	return []byte(o.plain), nil
}

// A file opens with the key its name gives, into its top-level values by name.
func TestValuesDecryptOpensWithTheNamedKey(t *testing.T) {
	dir := t.TempDir()
	_, _ = agekey.Create(dir, fixture.AgeKey)
	o := &opener{plain: `{"` + fixture.Secret + `":"` + fixture.SecretValue + `"}`}

	got, err := sops.Values{Tool: o, Keys: dir}.Decrypt(t.Context(), fixture.AgeKey, fixture.SecretsFile, []byte(fixture.Message))

	// Require the value and the named key's file
	if err != nil || got[fixture.Secret] != fixture.SecretValue || o.keyFile != agekey.Path(dir, fixture.AgeKey) {
		t.Errorf("Decrypt() = %v, %v, opened with %q", got, err, o.keyFile)
	}
}

// A key the home lacks is turned away before SOPS runs.
func TestValuesDecryptTurnsAwayAnUnknownKey(t *testing.T) {
	o := &opener{}

	_, err := sops.Values{Tool: o, Keys: t.TempDir()}.Decrypt(t.Context(), fixture.AgeKey, fixture.SecretsFile, []byte(fixture.Message))

	// Require the unknown key and no run
	if !errors.Is(err, agekey.ErrUnknown) || o.keyFile != "" {
		t.Errorf("Decrypt() = %v, opened with %q, want ErrUnknown and no run", err, o.keyFile)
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
