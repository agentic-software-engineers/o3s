package sops

import (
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
	// Write a dotenv line
	if format == Dotenv {
		return []byte(key + "=" + value + "\n"), nil
	}
	// Write a JSON object, which YAML reads as well
	return json.Marshal(map[string]string{key: value})
}

// Put stores a value under a top-level key of a document, encrypting a new document to the recipient and setting the
// key in an encrypted one with the key file.
func Put(ctx context.Context, t Tool, name string, doc []byte, keyFile, recipient, key, value string) ([]byte, error) {
	// Encrypt a new document to the recipient
	if doc == nil {
		plain, err := Plain(name, key, value)
		// Hand back a value the format fails to hold
		if err != nil {
			return nil, err
		}
		return t.Encrypt(ctx, name, plain, recipient)
	}
	// Hand back a value the format fails to hold
	if _, err := holding(name, value); err != nil {
		return nil, err
	}
	return t.Set(ctx, name, doc, keyFile, key, value)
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

// jsonString encodes a text as a JSON string, the form SOPS reads a set's path and value in.
func jsonString(s string) string {
	b, _ := json.Marshal(s) //nolint:errchkjson // every string encodes
	return string(b)
}
