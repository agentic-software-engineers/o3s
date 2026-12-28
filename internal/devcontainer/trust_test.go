package devcontainer_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
)

// trusted is a config whose trust feature installs ahead of the features it names, in that order.
func trusted(features ...string) string {
	keys := []string{fmt.Sprintf("%q: {}", devcontainer.Trust)}
	order := []string{fmt.Sprintf("%q", devcontainer.Trust)}
	// Name every feature beside the trust feature, in the order given
	for _, f := range features {
		keys = append(keys, fmt.Sprintf("%q: {}", f))
		order = append(order, fmt.Sprintf("%q", f))
	}
	return fmt.Sprintf(`{"features": {%s}, "overrideFeatureInstallOrder": [%s]}`, strings.Join(keys, ", "), strings.Join(order, ", "))
}

// orderOf reads the install order a config's text holds, the trust feature among it.
func orderOf(t *testing.T, text string) []string {
	t.Helper()
	_, rest, ok := strings.Cut(text, `"overrideFeatureInstallOrder"`)
	// Hand back no order where the config lacks one
	if !ok {
		return nil
	}
	_, rest, _ = strings.Cut(rest, "[")
	list, _, _ := strings.Cut(rest, "]")
	var order []string
	// Take every quoted name of the list
	for item := range strings.SplitSeq(list, ",") {
		// Take a name that holds text
		if item = strings.Trim(strings.TrimSpace(item), `"`); item != "" {
			order = append(order, item)
		}
	}
	return order
}

// The trust feature stays out of the features and the install order the config hands back.
func TestTheTrustFeatureStaysOutOfView(t *testing.T) {
	home := aHomeWith(t, trusted(tool, other))
	c, err := devcontainer.Load(home)
	// Stop when the config fails to load
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}

	features, order := c.Features(), c.InstallOrder()

	// Report a trust feature in view
	if diff := cmp.Diff([]string{tool, other}, features); diff != "" {
		t.Errorf("Features() (-want +got):\n%s", diff)
	}
	// Report a trust feature in the order
	if diff := cmp.Diff([]string{tool, other}, order); diff != "" {
		t.Errorf("InstallOrder() (-want +got):\n%s", diff)
	}
}

// An order set on a config with the trust feature keeps the trust feature first, an empty one too.
func TestSetInstallOrderKeepsTheTrustFeatureFirst(t *testing.T) {
	for _, order := range [][]string{{other, tool}, nil} {
		got := edited(t, trusted(tool, other), func(c *devcontainer.Config) { c.SetInstallOrder(order) })

		// Report an order that leads with another feature
		if diff := cmp.Diff(append([]string{devcontainer.Trust}, order...), orderOf(t, got)); diff != "" {
			t.Errorf("order after SetInstallOrder(%v) (-want +got):\n%s", order, diff)
		}
	}
}

// Trust names the trust feature in a config that lacks it and puts it first, ahead of the order the config held.
func TestTrustPutsTheTrustFeatureFirst(t *testing.T) {
	config := fmt.Sprintf(`{"features": {%q: {}}, "overrideFeatureInstallOrder": [%q]}`, tool, tool)

	got := edited(t, config, (*devcontainer.Config).Trust)

	// Report an order that leads with another feature
	if diff := cmp.Diff([]string{devcontainer.Trust, tool}, orderOf(t, got)); diff != "" {
		t.Errorf("order after Trust() (-want +got):\n%s", diff)
	}
	// Report a config that names the trust feature anywhere but its features
	if !strings.Contains(got, fmt.Sprintf("%q: {}", devcontainer.Trust)) {
		t.Errorf("config after Trust() = %s, want the trust feature among its features", got)
	}
}

// Trust leaves a config that holds the trust feature first as it was.
func TestTrustLeavesATrustedConfig(t *testing.T) {
	config := edited(t, trusted(tool), (*devcontainer.Config).Trust)

	got := edited(t, config, (*devcontainer.Config).Trust)

	// Report a config the second call changed
	if got != config {
		t.Errorf("config after a second Trust() = %s, want %s", got, config)
	}
}

// An order set on a config free of the trust feature leaves the trust feature out, for a home the stack is yet to
// bring it into.
func TestSetInstallOrderLeavesAnUntrustedConfigUntrusted(t *testing.T) {
	got := edited(t, aConfig, func(c *devcontainer.Config) { c.SetInstallOrder([]string{tool}) })

	// Report a trust feature the config lacks the folder for
	if strings.Contains(got, devcontainer.Trust) {
		t.Errorf("config after SetInstallOrder() = %s, want it free of the trust feature", got)
	}
}
