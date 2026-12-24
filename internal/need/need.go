// Package need names what a machine needs to run a home one way, each need met or missing with what to do about it.
package need

// Need is one thing a way of running a home needs from the machine: the name its row shows, whether the machine meets
// it, and the line that says what the machine has or what to do.
type Need struct {
	// Name is the plain name of the need, the same whether met or missing.
	Name string
	// Met marks a need the machine meets.
	Met bool
	// Software marks a program the machine installs, which a met need names as installed and any other as ready.
	Software bool
	// Says names what the machine has where the need is met, and what to do where it is missing.
	Says string
	// Err is what a step that needs it hands back where it is missing.
	Err error
}

// Missing hands back the error of the first missing need, and nil where the machine meets them all.
func Missing(needs []Need) error {
	// Look for the first need the machine misses
	for _, n := range needs {
		// Hand back the first missing need's error
		if !n.Met {
			return n.Err
		}
	}
	return nil
}
