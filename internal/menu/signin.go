package menu

import (
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// SignIn is a sign-in the home knows: whether its tool takes stand-ins, whether the user lets its real tokens pass
// through, and whether the host holds a grant of it.
type SignIn struct {
	Name                            string
	StandIns, Passthrough, SignedIn bool
}

// State is the one state a sign-in shows by: passing its tokens through, off where its tool checks its tokens, and
// signed in or not otherwise.
func (s SignIn) State() status.Word {
	// Name the state the sign-in is in, passthrough first since it holds whatever the tool does
	switch {
	case s.Passthrough:
		return status.Passthrough
	case !s.StandIns:
		return status.Off
	case s.SignedIn:
		return status.SignedIn
	}
	return status.NotSignedIn
}

// Values a sign-in's detail answers with.
const (
	passthrough = "passthrough"
	protect     = "protect"
)

// signInMark opens the value a sign-in's binding answers with in the firewall's secrets, so the pick leads to the
// sign-in in place of its host.
const signInMark = "+signin:"

// signInPick is the value a sign-in's binding on a host answers with in the firewall's secrets.
func signInPick(name, host string) string {
	return signInMark + name + "@" + host
}

// inTheCage says where the real tokens of a sign-in under passthrough live.
const inTheCage = "real ones live in the cage, where its tool holds them itself"

// PassthroughWarning says where a sign-in's real tokens live once they pass through, as the CLI and the menu ask it.
func PassthroughWarning(name string) string {
	return "The real tokens of " + name + " then live in the cage, where its tool holds them itself"
}

// Protected says what protecting a sign-in leaves: its real tokens on the host, or the sign-in off where its tool
// checks its tokens.
func Protected(name string, standIns bool) string {
	// Name the sign-in off where its tool takes no stand-ins
	if !standIns {
		return name + " is off, as its tool checks its tokens and takes no stand-ins"
	}
	return name + " keeps its real tokens on the host and hands the cage stand-ins"
}

// signIn hands back the sign-in the home knows under a name, and reports whether it knows one.
func (h Home) signIn(name string) (SignIn, bool) {
	i := slices.IndexFunc(h.SignIns, func(s SignIn) bool { return s.Name == name })
	// Report a name the home knows no sign-in under
	if i < 0 {
		return SignIn{}, false
	}
	return h.SignIns[i], true
}

// pickedSignIn hands back the sign-in a pick of the firewall's secrets leads to, and reports whether it leads to one.
func pickedSignIn(h Home, pick string) (SignIn, bool) {
	rest, marked := strings.CutPrefix(pick, signInMark)
	// Report a pick that leads to a host
	if !marked {
		return SignIn{}, false
	}
	name, _, _ := strings.Cut(rest, "@")
	return h.signIn(name)
}

// valueOf is the state a host's binding shows in place of a value: the sign-in's state, or whether the secret holds
// its value.
func valueOf(h Home, name string) status.Word {
	// Show a sign-in by its state
	if s, ok := h.signIn(name); ok {
		return s.State()
	}
	return SecretState(!waits(h, name))
}

// signInFacts are the facts a sign-in's detail shows: its state, where its tokens live, and the hosts that bind it.
func signInFacts(h Home, s SignIn) []Fact {
	tokens := "stay on the host, the cage holds stand-ins"
	// Say where the tokens live in the sign-in's state
	switch {
	case s.Passthrough:
		tokens = inTheCage
	case !s.StandIns:
		tokens = "stay out of the cage until they pass through, as its tool checks them"
	}
	return []Fact{
		{Label: "State", State: s.State()},
		{Label: "Tokens", Value: tokens},
		{Label: "Hosts", Value: words.Or(strings.Join(carrying(h, s.Name), ", "), none)},
	}
}

// signInDialog shows a sign-in's facts with the one change its state offers, passthrough or protection, then the
// review of that change.
func signInDialog(h Home, a Answers, s SignIn) (Question, bool) {
	// Show the sign-in's facts and the change its state offers
	if !a.has("action") {
		action := Option{Value: passthrough, Label: "Pass its tokens through"}
		// Offer protection to a sign-in that passes its tokens through
		if s.Passthrough {
			action = Option{Value: protect, Label: "Protect its tokens"}
		}
		return detail(s.Name, signInFacts(h, s), action), false
	}
	rows := []Row{{Label: "Sign-in", Value: s.Name}, {Label: "Hosts", Value: words.Or(words.JoinAnd(carrying(h, s.Name)), none)}}
	// Review the change the user chose
	switch a.get("action") {
	case passthrough:
		return ask(a, review("Let "+s.Name+" pass its tokens through?", PassthroughWarning(s.Name)+".", rows, Action{Verb: "Apply", Note: "lets the real tokens into the cage"}))
	case protect:
		about := s.Name + " then keeps its real tokens on the host and hands the cage stand-ins."
		// Say that protection turns off a sign-in whose tool checks its tokens
		if !s.StandIns {
			about = s.Name + " is then off, as its tool checks its tokens and takes no stand-ins."
		}
		return ask(a, review("Protect "+s.Name+"?", about, rows, Action{Verb: "Protect", Note: "keeps the real tokens on the host"}))
	}
	return Question{}, true
}

// signInPlan builds the command a sign-in's review leads to, once the user takes it.
func signInPlan(a Answers, s SignIn) []Command {
	// Leave the sign-in as it was where the user declines
	if !confirmed(a) {
		return nil
	}
	// Build the command of the change the user chose
	switch a.get("action") {
	case passthrough:
		return []Command{{Args: []string{"secret", "passthrough", s.Name, "--yes"}}}
	case protect:
		return []Command{{Args: []string{"secret", "protect", s.Name}}}
	}
	return nil
}
