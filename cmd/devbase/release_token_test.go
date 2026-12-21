// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for the GitHub token lookup of the release command.

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/getoutreach/gobox/pkg/exec"
	"github.com/getoutreach/gobox/pkg/exec/execstub"
	"gotest.tools/v3/assert"
)

// isolateTokenEnv clears the variables that the lookup reads, and
// restores them when the test ends.
func isolateTokenEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "OUTREACH_GITHUB_TOKEN", "CI"} {
		t.Setenv(name, "")
	}
}

func TestExportGitHubToken(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		find      tokenFinder
		wantToken string
		wantCalls int
	}{
		{
			name:      "GH_TOKEN is kept and not looked up",
			env:       map[string]string{"GH_TOKEN": "from-env"},
			find:      func() (string, error) { return "from-machine", nil },
			wantToken: "from-env",
		},
		{
			name:      "GITHUB_TOKEN is not looked up",
			env:       map[string]string{"GITHUB_TOKEN": "from-env"},
			find:      func() (string, error) { return "from-machine", nil },
			wantToken: "",
		},
		{
			name:      "CI is not looked up",
			env:       map[string]string{"CI": "true"},
			find:      func() (string, error) { return "from-machine", nil },
			wantToken: "",
		},
		{
			name:      "the token of the machine is exported",
			find:      func() (string, error) { return "from-machine", nil },
			wantToken: "from-machine",
			wantCalls: 1,
		},
		{
			name:      "a failed lookup is not an error",
			find:      func() (string, error) { return "", os.ErrNotExist },
			wantToken: "",
			wantCalls: 1,
		},
		{
			name:      "an empty token is not exported",
			find:      func() (string, error) { return "", nil },
			wantToken: "",
			wantCalls: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateTokenEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			calls := 0
			find := func() (string, error) {
				calls++
				return tt.find()
			}

			assert.NilError(t, exportGitHubToken(find))
			assert.Equal(t, os.Getenv("GH_TOKEN"), tt.wantToken)
			assert.Equal(t, calls, tt.wantCalls)
		})
	}
}

// notFound is the error of LookPath for a missing executable.
func notFound(name string) error {
	return &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func TestFindGitHubToken(t *testing.T) {
	isolateTokenEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(skipValidateAuthEnv, "keep")

	// Without a file, a login of gh gives the token. gobox must not start
	// "gh auth login", so the variable is true while gh runs.
	var during string
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("mise", notFound("mise"))
	stubs.RegisterLookPath("gh", "/usr/bin/gh")
	stubs.Register(execstub.Exact("/usr/bin/gh", "auth", "token"), execstub.Result{
		Stdout: "ghp_from_gh\n",
		Func: func(context.Context, *exec.Cmd, io.Reader, io.Writer, io.Writer) error {
			during = os.Getenv(skipValidateAuthEnv)
			return nil
		},
	})
	token, err := findGitHubToken(stubs)
	assert.NilError(t, err)
	assert.Equal(t, token, "ghp_from_gh")
	assert.Equal(t, during, "true")
	assert.Equal(t, os.Getenv(skipValidateAuthEnv), "keep")

	// The file comes before gh, which is not run.
	assert.NilError(t, os.MkdirAll(filepath.Join(home, ".outreach"), 0o700))
	assert.NilError(t, os.WriteFile(filepath.Join(home, ".outreach", "github.token"), []byte("ghp_file\n"), 0o600))
	token, err = findGitHubToken(execstub.NewStubs(t))
	assert.NilError(t, err)
	assert.Equal(t, token, "ghp_file")
	assert.Equal(t, os.Getenv(skipValidateAuthEnv), "keep")
}

func TestFindGitHubTokenNoToken(t *testing.T) {
	isolateTokenEnv(t)
	t.Setenv("HOME", t.TempDir())
	// t.Setenv restores the variable when the test ends.
	t.Setenv(skipValidateAuthEnv, "")
	assert.NilError(t, os.Unsetenv(skipValidateAuthEnv))

	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("mise", notFound("mise"))
	stubs.RegisterLookPathError("gh", notFound("gh"))
	_, err := findGitHubToken(stubs)
	assert.Assert(t, err != nil, "no token on the machine")

	// The variable is removed again when it was not set before.
	_, set := os.LookupEnv(skipValidateAuthEnv)
	assert.Assert(t, !set)
}
