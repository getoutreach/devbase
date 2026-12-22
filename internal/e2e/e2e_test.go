// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for how the e2e runner finds and runs devenv and its other commands.

package e2e

import (
	"testing"

	"github.com/getoutreach/gobox/pkg/exec"
	"github.com/getoutreach/gobox/pkg/exec/execstub"
	"gotest.tools/v3/assert"
)

// devenvNotFound is the error of LookPath for a missing devenv.
func devenvNotFound() error {
	return &exec.Error{Name: "devenv", Err: exec.ErrNotFound}
}

func TestFindDevenvFromPath(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPath("devenv", "/bin/devenv")
	r := &runner{ex: stubs}

	path, err := r.findDevenv(t.Context())
	assert.NilError(t, err)
	assert.Equal(t, path, "/bin/devenv")

	// The path is cached, so the next call does not look it up again.
	stubs.RegisterLookPathError("devenv", devenvNotFound())
	path, err = r.findDevenv(t.Context())
	assert.NilError(t, err)
	assert.Equal(t, path, "/bin/devenv")
}

func TestFindDevenvFromMise(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("devenv", devenvNotFound())
	// The stub answers one command, so a second 'mise which devenv' fails the test.
	stubs.Register(execstub.Exact("mise", "which", "devenv"), execstub.Result{Stdout: "/mise/devenv\n"})
	r := &runner{ex: stubs}

	for range 2 {
		path, err := r.findDevenv(t.Context())
		assert.NilError(t, err)
		assert.Equal(t, path, "/mise/devenv")
	}
}

func TestFindDevenvMiseFails(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("devenv", devenvNotFound())
	stubs.Register(execstub.Exact("mise", "which", "devenv"), execstub.Result{ExitCode: 1, Stderr: "no devenv"})

	_, err := (&runner{ex: stubs}).findDevenv(t.Context())
	assert.ErrorContains(t, err, "mise which devenv failed: no devenv")
}

func TestFindDevenvNotFound(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("devenv", devenvNotFound())
	stubs.Register(execstub.Exact("mise", "which", "devenv"), execstub.Result{Stdout: "\n"})

	_, err := (&runner{ex: stubs}).findDevenv(t.Context())
	assert.ErrorContains(t, err, "devenv binary not found in PATH or via mise")
}

func TestRunDevenvPassthrough(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPath("devenv", "/bin/devenv")
	// devenv does not check for an update, and gets the arguments after that flag.
	stubs.Register(execstub.Exact("/bin/devenv", "--skip-update", "apps", "deploy", "."), execstub.Result{})
	stubs.Register(execstub.Exact("/bin/devenv", "--skip-update", "apps", "e2e"), execstub.Result{ExitCode: 1})
	r := &runner{ex: stubs}

	assert.NilError(t, r.runDevenvPassthrough(t.Context(), "apps", "deploy", "."))
	err := r.runDevenvPassthrough(t.Context(), "apps", "e2e")
	assert.ErrorContains(t, err, "Failed to run devenv command")
}

func TestIsDevenvProvisioned(t *testing.T) {
	for _, tt := range []struct {
		name string
		code int
		want bool
	}{
		{"status succeeds", 0, true},
		{"status fails", 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubs := execstub.NewStubs(t)
			stubs.RegisterLookPath("devenv", "/bin/devenv")
			stubs.Register(execstub.Exact("/bin/devenv", "--skip-update", "status"), execstub.Result{ExitCode: tt.code})

			got, err := (&runner{ex: stubs}).isDevenvProvisioned(t.Context())
			assert.NilError(t, err)
			assert.Equal(t, got, tt.want)
		})
	}
}

func TestIsDevenvProvisionedNoDevenv(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("devenv", devenvNotFound())
	stubs.Register(execstub.Exact("mise", "which", "devenv"), execstub.Result{ExitCode: 1})

	_, err := (&runner{ex: stubs}).isDevenvProvisioned(t.Context())
	assert.ErrorContains(t, err, "Failed to create devenv status command")
}

func TestRunDevconfig(t *testing.T) {
	stubs := execstub.NewStubs(t)
	stubs.Register(execstub.Exact("./scripts/shell-wrapper.sh", "devconfig.sh"), execstub.Result{Stdout: "done"})
	assert.NilError(t, (&runner{ex: stubs}).runDevconfig(t.Context()))

	// The error is the output of the command.
	stubs = execstub.NewStubs(t)
	stubs.Register(execstub.Exact("./scripts/shell-wrapper.sh", "devconfig.sh"),
		execstub.Result{Stdout: "devconfig failed", ExitCode: 1})
	err := (&runner{ex: stubs}).runDevconfig(t.Context())
	assert.Error(t, err, "devconfig failed")
}
