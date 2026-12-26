package menu

// credential is the group that holds the secrets the proxy injects and the keys the home holds.
const credential = "credential"

// The credential view's tabs.
const (
	secretsTab = "Secrets"
	keysTab    = "Keys"
)

// credentialView shows the secrets the proxy injects and, inside a home, the keys it holds, each on its own tab, open
// at the tab the answers name.
func credentialView(h Home, a Answers) Question {
	tabs := []Tab{secretTab(h)}
	// Show the keys of a home
	if h.Exists {
		tabs = append(tabs, keyTab(h))
	}
	return Question{Key: "view", Kind: View, Title: "Which credential?", Role: "Credential", Tabs: tabs, Default: []string{a.get("tab")}}
}

// credentialDialog follows the secret or the key dialog by the tab the user picked in, starting at the view.
func credentialDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return credentialView(h, a), false
	}
	// Follow the dialog of the tab
	if tab, _ := view(a); tab == keysTab {
		return keyDialog(h, a)
	}
	return secretDialog(h, a)
}

// credentialPlan builds the command lines of the tab the user picked in.
func credentialPlan(h Home, a Answers) []Command {
	// Build the plan of the tab
	if tab, _ := view(a); tab == keysTab {
		return keyPlan(a)
	}
	return secretPlan(h, a)
}
