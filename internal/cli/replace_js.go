package cli

import "errors"

// errOneProcess names a step that turns into another binary, which the browser leaves to a machine, as it runs o3s
// alone.
var errOneProcess = errors.New("the browser runs o3s alone, and this step runs with the o3s CLI on a machine")

// replaceProcess leaves another binary to a machine.
func replaceProcess(string, []string) error {
	return errOneProcess
}
