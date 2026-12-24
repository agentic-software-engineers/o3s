package config

// IsKeyName reports whether a name reads as the name of a key on the host, the way a job's policy names it.
func IsKeyName(name string) bool {
	return jobName.MatchString(name)
}
