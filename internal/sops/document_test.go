package sops_test

import (
	"context"
	"errors"
	"slices"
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

// recorder records the calls Put makes of SOPS, opening a document into the plain one it holds and encrypting a
// document into a marker.
type recorder struct {
	plain     string
	calls     []string
	opened    []byte
	keyFile   string
	encrypted string
	recipient string
}

// encrypted is what the recorder hands back for any document it encrypts.
const encrypted = "ENC[document]"

// Encrypt records the plain document and its recipient, and hands back the marker.
func (r *recorder) Encrypt(_ context.Context, _ string, plain []byte, recipient string) ([]byte, error) {
	r.calls = append(r.calls, "encrypt")
	r.encrypted, r.recipient = string(plain), recipient
	return []byte(encrypted), nil
}

// Decrypt records the document and the key file, and hands back the plain document.
func (r *recorder) Decrypt(_ context.Context, _ string, doc []byte, keyFile string) ([]byte, error) {
	r.calls = append(r.calls, "decrypt")
	r.opened, r.keyFile = doc, keyFile
	return []byte(r.plain), nil
}

// A new document is encrypted to the recipient without opening anything.
func TestPutEncryptsANewDocument(t *testing.T) {
	r := &recorder{}

	got, err := sops.Put(t.Context(), r, fixture.SecretsFile, nil, fixture.AgeKeyFile, fixture.AgeRecipient, fixture.Secret, fixture.SecretValue)

	want := `{"` + fixture.Secret + `":"` + fixture.SecretValue + `"}`
	// Require one encryption of the value to the recipient
	if err != nil || string(got) != encrypted || !slices.Equal(r.calls, []string{"encrypt"}) || r.encrypted != want || r.recipient != fixture.AgeRecipient {
		t.Errorf("Put() = %q, %v, calls %v, encrypted %q to %q, want %q to %q", got, err, r.calls, r.encrypted, r.recipient, want, fixture.AgeRecipient)
	}
}

// An existing document opens with the key file, and its values go with the value into a document encrypted afresh to
// the recipient, each key in its place, so nothing of the file it came from reaches the new one.
func TestPutEncryptsAnExistingDocumentAfresh(t *testing.T) {
	r := &recorder{plain: `{"` + fixture.Secret + `":"` + fixture.TokenValue + `","` + fixture.OtherSecret + `":{"nested":[1,2]}}`}

	got, err := sops.Put(t.Context(), r, fixture.SecretsFile, []byte(fixture.Message), fixture.AgeKeyFile, fixture.AgeRecipient, fixture.Secret, fixture.SecretValue)

	want := `{"` + fixture.Secret + `":"` + fixture.SecretValue + `","` + fixture.OtherSecret + `":{"nested":[1,2]}}`
	// Require the document opened with the key file, then one fresh encryption to the recipient
	if err != nil || string(got) != encrypted || !slices.Equal(r.calls, []string{"decrypt", "encrypt"}) || string(r.opened) != fixture.Message || r.keyFile != fixture.AgeKeyFile {
		t.Errorf("Put() = %q, %v, calls %v, opened %q with %q", got, err, r.calls, r.opened, r.keyFile)
	}
	// Require the values in their places, the value replaced, and the recipient alone
	if r.encrypted != want || r.recipient != fixture.AgeRecipient {
		t.Errorf("encrypted %q to %q, want %q to %q", r.encrypted, r.recipient, want, fixture.AgeRecipient)
	}
}

// A new key of an existing dotenv document goes after the lines it holds.
func TestPutAddsALineToAnExistingDotenvDocument(t *testing.T) {
	r := &recorder{plain: `{"` + fixture.OtherSecret + `":"` + fixture.TokenValue + `"}`}

	_, err := sops.Put(t.Context(), r, fixture.DotenvSecretsFile, []byte(fixture.Message), fixture.AgeKeyFile, fixture.AgeRecipient, fixture.Secret, fixture.SecretValue)

	want := fixture.OtherSecret + "=" + fixture.TokenValue + "\n" + fixture.Secret + "=" + fixture.SecretValue + "\n"
	// Require both lines
	if err != nil || r.encrypted != want {
		t.Errorf("Put() = %v, encrypted %q, want %q", err, r.encrypted, want)
	}
}

// A dotenv document whose value holds no text of one line is turned away before anything is encrypted.
func TestPutTurnsAwayADotenvValueOfNoText(t *testing.T) {
	r := &recorder{plain: `{"` + fixture.OtherSecret + `":{"nested":true}}`}

	_, err := sops.Put(t.Context(), r, fixture.DotenvSecretsFile, []byte(fixture.Message), fixture.AgeKeyFile, fixture.AgeRecipient, fixture.Secret, fixture.SecretValue)

	// Require the format's refusal and no encryption
	if !errors.Is(err, sops.ErrFormat) || slices.Contains(r.calls, "encrypt") {
		t.Errorf("Put() = %v, calls %v, want ErrFormat and no encryption", err, r.calls)
	}
}

// An existing document that opens into no object is turned away before anything is encrypted.
func TestPutTurnsAwayADocumentOfNoObject(t *testing.T) {
	r := &recorder{plain: `["` + fixture.SecretValue + `"]`}

	_, err := sops.Put(t.Context(), r, fixture.SecretsFile, []byte(fixture.Message), fixture.AgeKeyFile, fixture.AgeRecipient, fixture.Secret, fixture.SecretValue)

	// Require the format's refusal and no encryption
	if !errors.Is(err, sops.ErrFormat) || slices.Contains(r.calls, "encrypt") {
		t.Errorf("Put() = %v, calls %v, want ErrFormat and no encryption", err, r.calls)
	}
}

// A value of several lines is turned away for an encrypted dotenv document before SOPS runs.
func TestPutTurnsAwayLinesForAnEncryptedDotenvDocument(t *testing.T) {
	r := &recorder{}

	_, err := sops.Put(t.Context(), r, fixture.DotenvSecretsFile, []byte(fixture.Message), fixture.AgeKeyFile, fixture.AgeRecipient, fixture.Secret, fixture.SecretValueLines)

	// Require the refusal and no call
	if !errors.Is(err, sops.ErrFormat) || len(r.calls) != 0 {
		t.Errorf("Put() = %v, calls %v, want ErrFormat and no call", err, r.calls)
	}
}
