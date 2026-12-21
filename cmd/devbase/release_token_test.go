// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for the GitHub token lookup of the release command.

package main

import (
	"context"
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
			find:      func(context.Context) (string, error) { return "from-machine", nil },
			wantToken: "from-env",
		},
		{
			name:      "GITHUB_TOKEN is not looked up",
			env:       map[string]string{"GITHUB_TOKEN": "from-env"},
			find:      func(context.Context) (string, error) { return "from-machine", nil },
			wantToken: "",
		},
		{
			name:      "CI is not looked up",
			env:       map[string]string{"CI": "true"},
			find:      func(context.Context) (string, error) { return "from-machine", nil },
			wantToken: "",
		},
		{
			name:      "the token of the machine is exported",
			find:      func(context.Context) (string, error) { return "from-machine", nil },
			wantToken: "from-machine",
			wantCalls: 1,
		},
		{
			name:      "a failed lookup is not an error",
			find:      func(context.Context) (string, error) { return "", os.ErrNotExist },
			wantToken: "",
			wantCalls: 1,
		},
		{
			name:      "an empty token is not exported",
			find:      func(context.Context) (string, error) { return "", nil },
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
			find := func(ctx context.Context) (string, error) {
				calls++
				return tt.find(ctx)
			}

			assert.NilError(t, exportGitHubToken(t.Context(), find))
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
	// The release command does not depend on this variable.
	t.Setenv("GOBOX_SKIP_VALIDATE_AUTH", "")

	// Without a file, the login of gh gives the token.
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("mise", notFound("mise"))
	stubs.RegisterLookPath("gh", "/usr/bin/gh")
	stubs.Register(execstub.Exact("/usr/bin/gh", "auth", "token"), execstub.Result{Stdout: "ghp_from_gh\n"})
	token, err := findGitHubToken(t.Context(), stubs)
	assert.NilError(t, err)
	assert.Equal(t, token, "ghp_from_gh")

	// The file comes before gh, which is not run.
	assert.NilError(t, os.MkdirAll(filepath.Join(home, ".outreach"), 0o700))
	assert.NilError(t, os.WriteFile(filepath.Join(home, ".outreach", "github.token"), []byte("ghp_file\n"), 0o600))
	token, err = findGitHubToken(t.Context(), execstub.NewStubs(t))
	assert.NilError(t, err)
	assert.Equal(t, token, "ghp_file")
}

// TestFindGitHubTokenNeverLogsIn checks that a release command does not
// run "gh auth status" or "gh auth login", which the stubs would report.
func TestFindGitHubTokenNeverLogsIn(t *testing.T) {
	isolateTokenEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GOBOX_SKIP_VALIDATE_AUTH", "")
	hosts := filepath.Join(home, ".config", "gh", "hosts.yml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(hosts), 0o700))
	assert.NilError(t, os.WriteFile(hosts, []byte("github.com:\n  oauth_token: ghp_config\n"), 0o600))

	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("mise", notFound("mise"))
	stubs.RegisterLookPath("gh", "/usr/bin/gh")
	stubs.Register(execstub.Exact("/usr/bin/gh", "auth", "token"), execstub.Result{ExitCode: 1})
	token, err := findGitHubToken(t.Context(), stubs)
	assert.NilError(t, err)
	assert.Equal(t, token, "ghp_config")
}

func TestFindGitHubTokenNoToken(t *testing.T) {
	isolateTokenEnv(t)
	t.Setenv("HOME", t.TempDir())

	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPathError("mise", notFound("mise"))
	stubs.RegisterLookPathError("gh", notFound("gh"))
	_, err := findGitHubToken(t.Context(), stubs)
	assert.Assert(t, err != nil, "no token on the machine")
}
