package config

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// RenewWarnDays is how many days ahead of its end a secret warns, the default fnox v1.52.0 warns by.
const RenewWarnDays = 14

// Secret is what the home keeps of a secret the user set beside its value: when it ends.
type Secret struct {
	// Expires is when the secret ends, in UTC with whole seconds, and empty for one whose end stays unknown.
	Expires string `json:"expires,omitempty"`
}

// checkSecrets names the first secret whose name or end breaks the shape o3s writes.
func (c Config) checkSecrets() error {
	// Check every secret in the order of its name
	for _, name := range slices.Sorted(maps.Keys(c.Secrets)) {
		// Name a secret with a name no environment carries
		if !envName.MatchString(name) {
			return fmt.Errorf("%w secret name %q, want uppercase letters, digits and underscores", ErrInvalid, name)
		}
		// Name a secret whose end takes another shape
		if e := c.Secrets[name].Expires; e != "" && !validEndTime(e) {
			return fmt.Errorf("%w end %q of secret %s, want UTC with whole seconds like %s", ErrInvalid, e, name, EndTimeLayout)
		}
	}
	return nil
}

// SetSecretEnd names when a secret ends, and drops what the settings keep of it where the end is empty.
func (c *Config) SetSecretEnd(name, end string) {
	// Drop the secret's entry where it names no end
	if end == "" {
		delete(c.Secrets, name)
		return
	}
	// Make room for the first entry
	if c.Secrets == nil {
		c.Secrets = map[string]Secret{}
	}
	c.Secrets[name] = Secret{Expires: end}
}

// Renewed hands back when a secret set on a day ends after the given number of days, at the start of that day in UTC.
func Renewed(day time.Time, days int) string {
	y, m, d := day.Date()
	return EndTime(time.Date(y, m, d+days, 0, 0, 0, 0, time.UTC))
}
