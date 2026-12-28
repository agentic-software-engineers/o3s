package devcontainer

import "github.com/tailscale/hujson"

// Trust is the feature the stack installs ahead of every other, which puts the home's proxy CA into the image's trust
// store before any feature reaches out through the proxy. The config names it like any feature, and the model keeps it
// out of the features and the install order it hands back.
const Trust = "./o3s-trust"

// Trust names the trust feature among the config's features and puts it first in the install order.
func (c *Config) Trust() {
	// Name the trust feature where the config lacks it
	if !c.trusted() {
		c.set("features", func(m hujson.ObjectMember) bool { return name(m) == Trust }, Trust, map[string]any{})
	}
	c.SetInstallOrder(c.InstallOrder())
}

// trusted reports whether the config names the trust feature among its features.
func (c *Config) trusted() bool {
	// Look for the trust feature among the features
	for _, m := range c.find("features").Members {
		// Report the trust feature
		if name(m) == Trust {
			return true
		}
	}
	return false
}
