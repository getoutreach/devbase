// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for the GitHub token lookup of the release command.

package main

import (
	"os"
	"path/filepath"
	"testing"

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

func TestFindGitHubToken(t *testing.T) {
	isolateTokenEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	// With no gh or mise on the PATH, only the file can give a token.
	t.Setenv("PATH", t.TempDir())
	t.Setenv(skipValidateAuthEnv, "keep")

	_, err := findGitHubToken()
	assert.Assert(t, err != nil, "no token on the machine")
	assert.Equal(t, os.Getenv(skipValidateAuthEnv), "keep")

	assert.NilError(t, os.MkdirAll(filepath.Join(home, ".outreach"), 0o700))
	assert.NilError(t, os.WriteFile(filepath.Join(home, ".outreach", "github.token"), []byte("ghp_file\n"), 0o600))
	token, err := findGitHubToken()
	assert.NilError(t, err)
	assert.Equal(t, token, "ghp_file")
	assert.Equal(t, os.Getenv(skipValidateAuthEnv), "keep")

	// The variable is removed again when it was not set before.
	assert.NilError(t, os.Unsetenv(skipValidateAuthEnv))
	_, err = findGitHubToken()
	assert.NilError(t, err)
	_, set := os.LookupEnv(skipValidateAuthEnv)
	assert.Assert(t, !set)
}
