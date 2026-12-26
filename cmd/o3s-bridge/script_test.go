package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// TestMain runs the bridge under each name it answers to, as the cage's tool volume links them.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"o3s-bridge":         main,
		broker.GitProgram:    main,
		broker.DockerProgram: main,
	})
}

// Every scenario in the scripts holds for the bridge and the credential helpers it answers as.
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
			filled := filepath.Join(env.WorkDir, secrets.FilledFile)
			env.Setenv(broker.FilledVariable, filled)
			return os.WriteFile(filled, []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"+fixture.OtherSecret+"="+fixture.OtherSecretMarker+"\n"), 0o600)
		},
	})
}
