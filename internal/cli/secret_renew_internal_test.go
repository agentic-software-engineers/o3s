package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// A renewal names the rights as the host read them: unknown for a token whose rights stay out of the host's reach,
// never as held within the need, the ones beyond the need, or that they stay within it.
func TestRenewedWordsNameTheRightsAsTheHostReadThem(t *testing.T) {
	need := []string{fixture.Permission + ":" + fixture.Right}
	tests := map[string]struct {
		got  read
		want string
	}{
		"fine-grained": {got: read{Rights: rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings}, need: need, done: true}, want: string(status.RightsUnknown) + ", listed on " + fixture.TokenSettings},
		"beyond":       {got: read{Rights: rights.Rights{Kind: rights.App, Rights: []string{fixture.Permission + ":" + fixture.OtherRight}}, need: need, done: true}, want: "holding more than the features need: " + fixture.Permission + ":" + fixture.OtherRight},
		"within":       {got: read{Rights: rights.Rights{Kind: rights.App, Rights: need}, need: need, done: true}, want: "holding what the features need"},
		"unread":       {got: read{}, want: fixture.Secret + " ends on "},
	}
	// Name the rights of every read
	for name, tt := range tests {
		got := renewedWords(fixture.Secret, fixture.FarAheadText, tt.got)
		// Report words that miss the rights as read, or that call unknown rights the ones needed
		if !strings.Contains(got, tt.want) || tt.got.Unknown && strings.Contains(got, "what the features need") {
			t.Errorf("%s: renewedWords() = %q, want %q in it", name, got, tt.want)
		}
	}
}

// The start warns of a secret near its end and of one that has ended, each with the command that renews it.
func TestWarnEndingNamesTheSecretsToRenew(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(dir)
	var c config.Config
	c.SetSecretEnd(fixture.Secret, fixture.LongAgoText)
	c.SetSecretEnd(fixture.OtherSecret, fixture.FarAheadText)
	// Stop when the home stays unwritten or unrecorded
	if err := errors.Join(c.Save(dir), homes.Save(homes.Record{Name: homes.Default, Path: dir})); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	cmd := newCageStart()
	var errOut strings.Builder
	cmd.SetErr(&errOut)

	warnEnding(cmd)

	want := fixture.Secret + ": since " + fixture.LongAgo.Format(time.DateOnly) + " " + string(status.Expired) + ", renew it with: o3s secret add " + fixture.Secret + " --renew\n"
	// Require the ended secret alone, with its command
	if errOut.String() != want {
		t.Errorf("warnEnding() wrote %q, want %q", errOut.String(), want)
	}
}
