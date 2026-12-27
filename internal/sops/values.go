package sops

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
)

// Values opens a home's encrypted files on the host with the home's age keys, each key named the way a job's policy
// names it.
type Values struct {
	// Tool runs SOPS.
	Tool Tool
	// Keys is the folder of the home's age keys.
	Keys string
}

// Decrypt opens an encrypted file with the key the name gives, the file's name naming its format, and hands back its
// top-level values by their names.
func (v Values) Decrypt(ctx context.Context, key, name string, file []byte) (map[string]string, error) {
	// Hand back a key the home lacks
	if _, err := agekey.Load(v.Keys, key); err != nil {
		return nil, err
	}
	plain, err := v.Tool.Decrypt(ctx, name, file, agekey.Path(v.Keys, key))
	// Hand back a file the key fails to open
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	// Hand back a document that holds no object
	if err := json.Unmarshal(plain, &doc); err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrFormat, name, err)
	}
	values := make(map[string]string, len(doc))
	// Take every top-level value that is a text
	for k, val := range doc {
		s, ok := val.(string)
		// Turn away a value a job takes as no text
		if !ok {
			return nil, fmt.Errorf("%w %s: %s holds no text", ErrFormat, name, k)
		}
		values[k] = s
	}
	return values, nil
}
