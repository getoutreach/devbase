// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Finds a GitHub token for the release command when the
// environment has none.

package main

import (
	"fmt"
	"os"

	githubauth "github.com/getoutreach/gobox/pkg/cli/github"
	"github.com/getoutreach/gobox/pkg/exec"
)

// skipValidateAuthEnv is the variable that stops gobox from running
// "gh auth login" when gh has no login.
const skipValidateAuthEnv = "GOBOX_SKIP_VALIDATE_AUTH"

// tokenFinder returns a GitHub token that is stored on the machine.
type tokenFinder func() (string, error)

// exportGitHubToken sets GH_TOKEN to the token that find returns, when the
// environment has no token. The release command reads GH_TOKEN, then
// GITHUB_TOKEN, as semantic-release does. It does nothing in CI, where
// the job must give the token, and when find fails, so that a command
// that needs no token still works. Call it before the secrets of the
// environment are masked, and before the hooks start.
func exportGitHubToken(find tokenFinder) error {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "CI"} {
		if os.Getenv(name) != "" {
			return nil
		}
	}
	// A missing token is an error only for the commands that need one.
	token, err := find()
	if err != nil || token == "" {
		return nil
	}
	if err := os.Setenv("GH_TOKEN", token); err != nil {
		return fmt.Errorf("set GH_TOKEN: %w", err)
	}
	return nil
}

// findMachineGitHubToken is the tokenFinder of the release command. It
// finds the token with the real commands.
func findMachineGitHubToken() (string, error) {
	return findGitHubToken(exec.NewRealExec())
}

// findGitHubToken returns the token of the GitHub login of the machine,
// as the other Outreach tools find it: the file ~/.outreach/github.token,
// or the login of gh, which ex finds and runs. A release command must not
// ask for input, so it does not let gobox start "gh auth login".
func findGitHubToken(ex exec.Exec) (string, error) {
	prev, had := os.LookupEnv(skipValidateAuthEnv)
	if err := os.Setenv(skipValidateAuthEnv, "true"); err != nil {
		return "", fmt.Errorf("set %s: %w", skipValidateAuthEnv, err)
	}
	defer func() {
		if had {
			_ = os.Setenv(skipValidateAuthEnv, prev)
		} else {
			_ = os.Unsetenv(skipValidateAuthEnv)
		}
	}()

	token, err := githubauth.GetTokenWith(ex)
	return string(token), err
}
