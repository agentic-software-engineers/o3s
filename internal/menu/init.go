package menu

// initDialog asks to confirm a new home, which o3s makes inside its own VM, or whose files it keeps where the menu
// runs, its VM left to a machine home.
func initDialog(h Home, a Answers) (Question, bool) {
	where := ", inside its own VM"
	// Name the machine home that runs the VM of a home whose files alone live here
	if h.OnMachine {
		where = ", its files kept here and its VM left to a machine home"
	}
	return ask(a, Question{Key: "apply", Kind: Confirm, Title: "Apply?", Role: "Approval", Summary: "Creates the o3s home " + h.Name + where, Default: []string{yes}})
}

// initPlan makes the home inside its VM once the user confirms, handing the answer on so init is done asking.
func initPlan(a Answers) []Command {
	// Leave the machine as it was where the user declines
	if !confirmed(a) {
		return nil
	}
	return []Command{{Args: []string{"init", "--yes"}}}
}
