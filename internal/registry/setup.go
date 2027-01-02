package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// FeaturesRoot is where the cage keeps every feature's state dir.
const FeaturesRoot = "/home/ubuntu/features/"

// StateDir is the option through which o3s hands a feature the folder it keeps its data in.
const StateDir = "stateDir"

// ErrUnknownFeature marks a feature its store or the home lacks.
var ErrUnknownFeature = errors.New("unknown feature")

// Setup is what a feature sets up in a home: its tag, its options, the hosts it needs and its env.
type Setup struct {
	Ref     Ref
	Version string
	Options map[string]any
	// Offered are the options the feature offers, the one o3s sets itself among them.
	Offered []Option
	Hosts   []Host
	Env     []Env
	// OAuth are the sign-ins whose tokens the proxy keeps on the host.
	OAuth []OAuth
	// Rights are the rights the feature's tools need of each token, and how the host reads what the token holds.
	Rights []config.RightsSpec
	// After are the features this one installs after, as store/id.
	After []string
}

// Resolver works out what features set up and reads each store once.
type Resolver struct {
	stores map[string][]Feature
}

// Resolve finds a feature in its store and works out what it sets up, its tag the one the id names,
// else the store's major version.
func (r *Resolver) Resolve(ctx context.Context, ref Ref) (Setup, error) {
	features, err := r.Features(ctx, ref.Store)
	// Name the store whose features stay out of reach
	if err != nil {
		return Setup{}, fmt.Errorf("read the features of %s: %w", ref.Store, err)
	}
	i := slices.IndexFunc(features, func(f Feature) bool { return f.ID == ref.ID })
	// Turn away a feature the store lacks
	if i < 0 {
		return Setup{}, fmt.Errorf("%w %s", ErrUnknownFeature, ref.Package())
	}
	f := features[i]
	// Follow the store's major version where the id lacks a tag
	if ref.Tag == "" {
		ref.Tag = Major(f.Version)
	}
	dir := FeaturesRoot + ref.Package()
	s := Setup{Ref: ref, Version: f.Version, Hosts: f.Hosts, OAuth: f.OAuth, Rights: f.Rights, Offered: f.Options, After: f.After}
	// Give the feature its state dir where it takes one
	if slices.ContainsFunc(f.Options, func(o Option) bool { return o.Name == StateDir }) {
		s.Options = map[string]any{StateDir: dir}
	}
	// Fill the state dir into every variable
	for _, e := range f.Env {
		s.Env = append(s.Env, Env{Name: e.Name, Value: strings.ReplaceAll(e.Value, "${stateDir}", dir)})
	}
	return s, nil
}

// Features hands back a store's features, read from the registry the first time alone.
func (r *Resolver) Features(ctx context.Context, store string) ([]Feature, error) {
	// Take the features read before
	if features, ok := r.stores[store]; ok {
		return features, nil
	}
	features, err := Collection(ctx, store)
	// Hand back a store that fails to read, to be asked again next time
	if err != nil {
		return nil, err
	}
	// Start the memory on the first read
	if r.stores == nil {
		r.stores = map[string][]Feature{}
	}
	r.stores[store] = features
	return features, nil
}

// Major reads the major part of a version, and latest for a feature that lacks one.
func Major(version string) string {
	m, _, _ := strings.Cut(version, ".")
	// Follow the newest release of a feature that lacks a version
	if m == "" {
		return "latest"
	}
	return m
}

// PortsOf hands back the ports a feature names for a host, the HTTPS port where it lacks them.
func PortsOf(h Host) []int {
	// Take the HTTPS port where the feature lacks ports
	if len(h.Ports) == 0 {
		return []int{443}
	}
	return h.Ports
}
