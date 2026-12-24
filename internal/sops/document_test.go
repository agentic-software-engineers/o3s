package sops_test

import (
	"context"
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// A new YAML or JSON document holds the value under its top-level key as a JSON object, which YAML reads as well.
func TestPlainWritesAnObjectForYAMLAndJSON(t *testing.T) {
	want := `{"` + fixture.Secret + `":"` + fixture.SecretValue + `"}`
	// Check both formats that read an object
	for _, name := range []string{fixture.SecretsFile, fixture.JSONSecretsFile} {
		got, err := sops.Plain(name, fixture.Secret, fixture.SecretValue)

		// Require the object
		if err != nil || string(got) != want {
			t.Errorf("Plain(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
}

// A new dotenv document holds the value on one line.
func TestPlainWritesALineForDotenv(t *testing.T) {
	got, err := sops.Plain(fixture.DotenvSecretsFile, fixture.Secret, fixture.SecretValue)

	// Require the line
	if want := fixture.Secret + "=" + fixture.SecretValue + "\n"; err != nil || string(got) != want {
		t.Errorf("Plain() = %q, %v, want %q", got, err, want)
	}
}

// A value of several lines is turned away for a dotenv file, which holds one line per value.
func TestPlainTurnsAwayLinesForDotenv(t *testing.T) {
	_, err := sops.Plain(fixture.DotenvSecretsFile, fixture.Secret, fixture.SecretValueLines)

	// Require the format's refusal
	if !errors.Is(err, sops.ErrFormat) {
		t.Errorf("Plain() = %v, want ErrFormat", err)
	}
}

// A format without a top-level key for a single value is turned away.
func TestFormatOfTurnsAwayIni(t *testing.T) {
	_, err := sops.FormatOf(fixture.IniSecretsFile)

	// Require the format's refusal
	if !errors.Is(err, sops.ErrFormat) {
		t.Errorf("FormatOf() = %v, want ErrFormat", err)
	}
}

// recorder records which call Put makes of SOPS.
type recorder struct {
	sops.Tool
	called string
}

// Encrypt records the call and hands back the plain document.
func (r *recorder) Encrypt(_ context.Context, _ string, plain []byte, _ string) ([]byte, error) {
	r.called = "encrypt"
	return plain, nil
}

// Set records the call and hands back the document.
func (r *recorder) Set(_ context.Context, _ string, doc []byte, _, _, _ string) ([]byte, error) {
	r.called = "set"
	return doc, nil
}

// A new document is encrypted to the recipient.
func TestPutEncryptsANewDocument(t *testing.T) {
	r := &recorder{}

	_, err := sops.Put(t.Context(), r, fixture.SecretsFile, nil, "", fixture.AgeKey, fixture.Secret, fixture.SecretValue)

	// Require the encryption
	if err != nil || r.called != "encrypt" {
		t.Errorf("Put() = %v, called %q, want encrypt", err, r.called)
	}
}

// An encrypted document gets the key set in place.
func TestPutSetsTheKeyInAnEncryptedDocument(t *testing.T) {
	r := &recorder{}

	_, err := sops.Put(t.Context(), r, fixture.SecretsFile, []byte(fixture.Message), "", fixture.AgeKey, fixture.Secret, fixture.SecretValue)

	// Require the set
	if err != nil || r.called != "set" {
		t.Errorf("Put() = %v, called %q, want set", err, r.called)
	}
}

// A value of several lines is turned away for an encrypted dotenv document before SOPS runs.
func TestPutTurnsAwayLinesForAnEncryptedDotenvDocument(t *testing.T) {
	r := &recorder{}

	_, err := sops.Put(t.Context(), r, fixture.DotenvSecretsFile, []byte(fixture.Message), "", fixture.AgeKey, fixture.Secret, fixture.SecretValueLines)

	// Require the refusal and no call
	if !errors.Is(err, sops.ErrFormat) || r.called != "" {
		t.Errorf("Put() = %v, called %q, want ErrFormat and no call", err, r.called)
	}
}
