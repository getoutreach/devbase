// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for how a blob that is missing from a partial clone is fetched
// when the run is canceled or git stalls.

package gitdiff

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getoutreach/gobox/pkg/exec"
	"github.com/getoutreach/gobox/pkg/exec/execstub"
	"github.com/go-git/go-git/v5/plumbing"
	"gotest.tools/v3/assert"
)

// TestMergeBaseFilesCanceled checks that a canceled run reports the cancellation, and not that the
// objects are missing and the user needs a full clone.
func TestMergeBaseFilesCanceled(t *testing.T) {
	root, _, baseName := newTestRepo(t)
	clone := newPartialClone(t, root, "blob:none")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := MergeBaseFiles(ctx, clone, "origin/"+baseName, []string{"schema.graphql"})
	assert.Assert(t, errors.Is(err, context.Canceled), "got %v", err)
	assert.Assert(t, !errors.Is(err, ErrMissingObject), "got %v", err)
}

// TestBlobViaGitDoesNotWaitForChildProcesses checks that a canceled read returns even when a child
// process of git still holds the output of git, as ssh can while it waits for a stalled connection.
func TestBlobViaGitDoesNotWaitForChildProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test replaces git with a shell script")
	}

	// A git that starts a child process in the background, and then stalls with it.
	bin := t.TempDir()
	script := "#!/bin/sh\nsleep 10 &\nsleep 10\n"
	assert.NilError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := blobViaGit(ctx, exec.NewRealExec(), t.TempDir(), plumbing.NewHash(blobHash(baseContent)))
	assert.Assert(t, err != nil)
	assert.Assert(t, time.Since(start) < 6*time.Second, "blobViaGit waited %s for a child process", time.Since(start))
}

// gitBlobArgs returns the arguments with which blobViaGit runs git for the blob with the hash.
func gitBlobArgs(root string, hash plumbing.Hash) []string {
	return []string{"-C", root, "cat-file", "blob", hash.String()}
}

// TestBlobViaGitCommand checks the command that reads the blob: the arguments, the environment
// that stops a prompt for a password, and the wait delay that stops a stalled child process.
func TestBlobViaGitCommand(t *testing.T) {
	root := t.TempDir()
	hash := plumbing.NewHash(blobHash(baseContent))

	var env []string
	var waitDelay time.Duration
	stubs := execstub.NewStubs(t)
	stubs.Register(execstub.Exact("git", gitBlobArgs(root, hash)...), execstub.Result{
		Stdout: baseContent,
		Func: func(_ context.Context, cmd *exec.Cmd, _ io.Reader, _, _ io.Writer) error {
			env, waitDelay = cmd.Env, cmd.WaitDelay
			return nil
		},
	})

	content, err := blobViaGit(t.Context(), stubs, root, hash)
	assert.NilError(t, err)
	assert.Equal(t, content, baseContent)
	assert.Assert(t, slices.Contains(env, "GIT_TERMINAL_PROMPT=0"), "env: %v", env)
	assert.Equal(t, waitDelay, gitWaitDelay)
}

// TestBlobViaGitErrorHidesGitOutput checks that a failed read is a missing object, and that the
// error does not have the output of git, which can have the URL of the remote with credentials.
func TestBlobViaGitErrorHidesGitOutput(t *testing.T) {
	root := t.TempDir()
	hash := plumbing.NewHash(blobHash(baseContent))

	stubs := execstub.NewStubs(t)
	stubs.Register(execstub.Exact("git", gitBlobArgs(root, hash)...), execstub.Result{
		Stderr:   "fatal: unable to access https://user:secret@example.com/repo.git",
		ExitCode: 128,
	})

	_, err := blobViaGit(t.Context(), stubs, root, hash)
	assert.Assert(t, errors.Is(err, ErrMissingObject), "got %v", err)
	assert.Assert(t, !strings.Contains(err.Error(), "secret"), "got %v", err)
}

// TestBlobFetcherCanceled checks that a canceled run reports the cancellation, and not a missing
// object, when git fails.
func TestBlobFetcherCanceled(t *testing.T) {
	root := t.TempDir()
	hash := plumbing.NewHash(blobHash(baseContent))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	stubs := execstub.NewStubs(t)
	stubs.RegisterAnyTimes(execstub.Exact("git", gitBlobArgs(root, hash)...), execstub.Result{ExitCode: 128})

	_, err := (&blobFetcher{root: root, ex: stubs}).fetch(ctx, hash)
	assert.Assert(t, errors.Is(err, context.Canceled), "got %v", err)
}
