package supervise

import "strings"

// CommandLine joins the arguments into a Windows command line that a program's runtime splits back into the same
// arguments: an argument with a space, a tab or a quote goes in quotes, and the backslashes before a quote are doubled.
func CommandLine(args []string) string {
	quoted := make([]string, len(args))
	// Quote every argument on its own
	for i, a := range args {
		quoted[i] = cmdlineArg(a)
	}
	return strings.Join(quoted, " ")
}

// cmdlineArg is one argument as the command line carries it.
func cmdlineArg(a string) string {
	// Carry an empty argument as a pair of quotes
	if a == "" {
		return `""`
	}
	// Carry an argument free of spaces, tabs, quotes and backslashes as it is
	if !strings.ContainsAny(a, " \t\"\\") {
		return a
	}
	spaced := strings.ContainsAny(a, " \t")
	var b strings.Builder
	// Open the quotes around an argument with a space or a tab
	if spaced {
		b.WriteByte('"')
	}
	slashes := 0
	// Copy each byte, doubling the backslashes before a quote and escaping the quote
	for i := range len(a) {
		// Count backslashes, escape a quote and its backslashes, and reset the count after any other byte
		switch a[i] {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
		default:
			slashes = 0
		}
		b.WriteByte(a[i])
	}
	// Double the closing backslashes, which the closing quote would escape otherwise, and close the quotes
	if spaced {
		b.WriteString(strings.Repeat(`\`, slashes))
		b.WriteByte('"')
	}
	return b.String()
}
