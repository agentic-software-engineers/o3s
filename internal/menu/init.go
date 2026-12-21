package menu

// initDialog asks to confirm a new home, which o3s makes inside its own VM.
func initDialog(h Home, a Answers) (Question, bool) {
	return ask(a, Question{Key: "apply", Kind: Confirm, Title: "Apply?", Role: "Approval", Summary: "Creates the o3s home " + h.Name + ", inside its own VM", Default: []string{yes}})
}

// initPlan makes the home inside its VM once the user confirms, handing the answer on so init is done asking.
func initPlan(a Answers) []Command {
	// Leave the machine as it was where the user declines
	if !confirmed(a) {
		return nil
	}
	return []Command{{Args: []string{"init", "--yes"}}}
}
