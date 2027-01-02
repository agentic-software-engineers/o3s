package sops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ErrFormat marks a file whose format holds no top-level key for a single value.
var ErrFormat = errors.New("unsupported format")

// Format is the format SOPS reads a file in, by its extension.
type Format string

// The formats that hold a value under a top-level key.
const (
	YAML   Format = "yaml"
	JSON   Format = "json"
	Dotenv Format = "dotenv"
)

// FormatOf reads the format of a file by its extension, the way SOPS reads it, and turns away the formats without a
// top-level key for a single value.
func FormatOf(name string) (Format, error) {
	// Read the format SOPS takes from the extension
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		return YAML, nil
	case ".json":
		return JSON, nil
	case ".env":
		return Dotenv, nil
	}
	return "", fmt.Errorf("%w %s, want a .yaml, .yml, .json or .env file", ErrFormat, filepath.Base(name))
}

// Plain is a new document that holds one value under a top-level key, in the format of its file.
func Plain(name, key, value string) ([]byte, error) {
	format, err := holding(name, value)
	// Hand back a value the format fails to hold
	if err != nil {
		return nil, err
	}
	return render(name, format, []entry{{key, json.RawMessage(jsonString(value))}})
}

// Put stores a value under a top-level key and encrypts the whole document afresh to the recipient alone. An existing
// document opens with the key first, given by its private half, and its values go into the new document beside the
// value, so every write takes a new data key and o3s's own settings, whoever made the file before.
func Put(ctx context.Context, t Tool, name string, doc []byte, identity, recipient, key, value string) ([]byte, error) {
	format, err := holding(name, value)
	// Hand back a value the format fails to hold
	if err != nil {
		return nil, err
	}
	var entries []entry
	// Open an existing document to take its values over
	if doc != nil {
		plain, err := t.Decrypt(ctx, name, doc, identity)
		// Hand back a document the key fails to open
		if err != nil {
			return nil, err
		}
		entries, err = entriesOf(name, plain)
		// Hand back a document that holds no object
		if err != nil {
			return nil, err
		}
	}
	plain, err := render(name, format, with(entries, key, json.RawMessage(jsonString(value))))
	// Hand back values the format fails to hold
	if err != nil {
		return nil, err
	}
	return t.Encrypt(ctx, name, plain, recipient)
}

// entry is a document's top-level value under its key, as JSON.
type entry struct {
	key   string
	value json.RawMessage
}

// entriesOf reads a document's top-level values in the order the document holds them.
func entriesOf(name string, plain []byte) ([]entry, error) {
	dec := json.NewDecoder(bytes.NewReader(plain))
	// Hand back a document that opens no object
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w %s: the document holds no object", ErrFormat, filepath.Base(name))
	}
	var entries []entry
	// Read every key with its value
	for dec.More() {
		tok, err := dec.Token()
		// Hand back a key that fails to read
		if err != nil {
			return nil, fmt.Errorf("%w %s: %w", ErrFormat, filepath.Base(name), err)
		}
		key, _ := tok.(string)
		var value json.RawMessage
		// Hand back a value that fails to read
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("%w %s: %w", ErrFormat, filepath.Base(name), err)
		}
		entries = append(entries, entry{key, value})
	}
	return entries, nil
}

// with sets a value under its key, in the key's place where the entries hold it and after them otherwise.
func with(entries []entry, key string, value json.RawMessage) []entry {
	// Replace the value of a key the entries hold
	for i, e := range entries {
		// Take the entry of that key
		if e.key == key {
			entries[i].value = value
			return entries
		}
	}
	return append(entries, entry{key, value})
}

// render writes the entries as a document in the file's format: a dotenv line per text, or a JSON object, which YAML
// reads as well.
func render(name string, format Format, entries []entry) ([]byte, error) {
	var b bytes.Buffer
	// Write a dotenv line per value
	if format == Dotenv {
		// Write every value as its line
		for _, e := range entries {
			var text string
			// Turn away a value that holds no text of one line
			if err := json.Unmarshal(e.value, &text); err != nil || strings.ContainsAny(text, "\r\n") {
				return nil, fmt.Errorf("%w %s: %s holds no text of one line", ErrFormat, filepath.Base(name), e.key)
			}
			b.WriteString(e.key + "=" + text + "\n")
		}
		return b.Bytes(), nil
	}
	b.WriteByte('{')
	// Write every value under its key
	for i, e := range entries {
		// Separate a value from the one before
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsonString(e.key) + ":")
		b.Write(e.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// holding reads the format of a file and turns away a value it fails to hold, since a dotenv line holds one line.
func holding(name, value string) (Format, error) {
	format, err := FormatOf(name)
	// Turn away a value of several lines for a dotenv file
	if err == nil && format == Dotenv && strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("%w: a .env file holds a value of one line", ErrFormat)
	}
	return format, err
}

// jsonString encodes a text as a JSON string.
func jsonString(s string) string {
	b, _ := json.Marshal(s) //nolint:errchkjson // every string encodes
	return string(b)
}
