package main

import (
	"path/filepath"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
)

// TestMain runs the bridge under each name it answers to, as the cage's tool volume links them.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"o3s-bridge":         main,
		broker.GitProgram:    main,
		broker.DockerProgram: main,
		jobcall.Program:      main,
	})
}

// Every scenario in the scripts holds for the bridge, the credential helpers and the job command it answers as, beside
// a host that serves a home's jobs.
func TestScripts(t *testing.T) {
	testscript.Run(t, testscript.Params{
		Dir:                 "testdata/script",
		RequireExplicitExec: true,
		Setup: func(env *testscript.Env) error {
			// Hand every script the fixture's values by their names
			for name, value := range fixture.Env() {
				env.Setenv(name, value)
			}
			env.Setenv(broker.ConfigVariable, filepath.Join(env.WorkDir, "o3s.json"))
			env.Setenv(broker.MarkerVariable, fixture.Marker)
			return hostJobs(env)
		},
	})
}
