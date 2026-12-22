// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: Tests for the steps that the e2e runner takes, with its commands stubbed.

package e2e

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/getoutreach/gobox/pkg/box"
	"github.com/getoutreach/gobox/pkg/exec"
	"github.com/getoutreach/gobox/pkg/exec/execstub"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gotest.tools/v3/assert"
)

func TestMain(m *testing.M) {
	// The runner logs each step, and the tests do not need that.
	log.Logger = zerolog.Nop()
	os.Exit(m.Run())
}

const (
	// serviceYAML is a devenv.yaml of a service without dependencies.
	serviceYAML = "service: true\n"

	// cliYAML is a devenv.yaml of an application that is not a service.
	cliYAML = "service: false\n"

	// postDeployPath is where the repository keeps its post-deploy script.
	postDeployPath = "scripts/devenv/post-e2e-deploy.sh"

	// testScript is the script that runs the e2e tests.
	testScript = "./.bootstrap/shell/test.sh"

	// devenvBin is where the stubs put devenv.
	devenvBin = "/bin/devenv"
)

// blockUntilCanceled is a command that ends only when its context is done. It
// fails the test when the context is not done in time.
func blockUntilCanceled(t *testing.T) execstub.Result {
	t.Helper()
	return execstub.Result{
		Func: func(ctx context.Context, _ *exec.Cmd, _ io.Reader, _, _ io.Writer) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				// Not t.Fatal, because this is not the goroutine of the test.
				t.Error("the run did not cancel the command")
				return context.DeadlineExceeded
			}
		},
	}
}

// writeFile writes a file in the current folder, and makes its folders.
func writeFile(t *testing.T, name, content string) {
	t.Helper()
	assert.NilError(t, os.MkdirAll(filepath.Dir(name), 0o755))
	assert.NilError(t, os.WriteFile(name, []byte(content), 0o600))
}

// newRepo changes to a new folder with a devenv.yaml and a test file that
// has the or_e2e build tag. It also restores the environment that a run sets.
func newRepo(t *testing.T, devenvYAML string) {
	t.Helper()
	t.Setenv("TEST_TAGS", "")
	t.Chdir(t.TempDir())
	writeFile(t, "devenv.yaml", devenvYAML)
	writeFile(t, "e2e_test.go", "//go:build or_e2e\n\npackage e2e\n")
}

// ok registers a command that succeeds.
func ok(s *execstub.Stubs, name string, args ...string) {
	s.Register(execstub.Exact(name, args...), execstub.Result{})
}

// fails registers a command that fails.
func fails(s *execstub.Stubs, name string, args ...string) {
	s.Register(execstub.Exact(name, args...), execstub.Result{ExitCode: 1, Stdout: "it failed"})
}

// quietOpts are options for a run without a devenv to provision and without localizer.
func quietOpts() Options {
	return Options{SkipDevenvProvision: true, SkipLocalizer: true}
}

// run runs the e2e runner in the current folder with the stubs.
func run(t *testing.T, stubs *execstub.Stubs, opts Options) error {
	t.Helper()
	return (&runner{ex: stubs, opts: opts}).run(t.Context(), &box.Config{})
}

// okDevconfig registers a devconfig that succeeds.
func okDevconfig(s *execstub.Stubs) {
	ok(s, "./scripts/shell-wrapper.sh", "devconfig.sh")
}

func TestRunWithoutE2ETests(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "foo_test.go", "package foo\n")

	// No command is stubbed, so a command fails the test.
	r := &runner{ex: execstub.NewStubs(t)}
	assert.NilError(t, r.run(t.Context(), &box.Config{}))
}

func TestRunSetsVaultAddress(t *testing.T) {
	for _, tt := range []struct {
		name string
		ci   bool
		want string
	}{
		{"on a machine", false, "https://vault.example.com"},
		{"in CI", true, "https://vault.ci.example.com"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("VAULT_ADDR", "")
			t.Chdir(t.TempDir())

			conf := &box.Config{}
			conf.DeveloperEnvironmentConfig.VaultConfig.Enabled = true
			conf.DeveloperEnvironmentConfig.VaultConfig.Address = "https://vault.example.com"
			conf.DeveloperEnvironmentConfig.VaultConfig.AddressCI = "https://vault.ci.example.com"

			r := &runner{ex: execstub.NewStubs(t), opts: Options{CI: tt.ci}}
			assert.NilError(t, r.run(t.Context(), conf))
			assert.Equal(t, os.Getenv("VAULT_ADDR"), tt.want)
		})
	}
}

func TestRunApplicationThatIsNotAService(t *testing.T) {
	newRepo(t, cliYAML)
	stubs := execstub.NewStubs(t)
	okDevconfig(stubs)
	ok(stubs, "make", "build")
	ok(stubs, testScript)

	assert.NilError(t, run(t, stubs, quietOpts()))
	assert.Equal(t, os.Getenv("TEST_TAGS"), "or_test,or_e2e")
}

func TestRunService(t *testing.T) {
	newRepo(t, serviceYAML)
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPath("devenv", devenvBin)
	okDevconfig(stubs)
	ok(stubs, devenvBin, "--skip-update", "apps", "deploy", "--with-deps", ".")
	ok(stubs, testScript)

	assert.NilError(t, run(t, stubs, quietOpts()))
}

func TestRunOrder(t *testing.T) {
	newRepo(t, cliYAML)
	writeFile(t, postDeployPath, "#!/bin/sh\n")
	stubs := execstub.NewStubs(t, execstub.InOrder())
	ok(stubs, "make", "build")
	// Devconfig runs after the build, and before the post-deploy script and the tests.
	okDevconfig(stubs)
	ok(stubs, postDeployPath)
	ok(stubs, testScript)

	opts := quietOpts()
	opts.RequireDevconfigAfterDeploy = true
	assert.NilError(t, run(t, stubs, opts))
}

func TestRunErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		yaml string
		// requireDevconfigAfterDeploy runs devconfig after the deploy.
		requireDevconfigAfterDeploy bool
		// postDeploy makes the post-deploy script of the repository.
		postDeploy bool
		// stub registers the commands of the run.
		stub    func(s *execstub.Stubs, block execstub.Result)
		wantErr string
	}{
		{
			name: "the build fails",
			yaml: cliYAML,
			stub: func(s *execstub.Stubs, block execstub.Result) {
				fails(s, "make", "build")
				s.RegisterAnyTimes(execstub.Exact("./scripts/shell-wrapper.sh", "devconfig.sh"), block)
			},
			wantErr: "Error building application",
		},
		{
			name: "devconfig fails and stops the deploy",
			yaml: cliYAML,
			stub: func(s *execstub.Stubs, block execstub.Result) {
				fails(s, "./scripts/shell-wrapper.sh", "devconfig.sh")
				s.RegisterAnyTimes(execstub.Exact("make", "build"), block)
			},
			wantErr: "Failed to run devconfig: it failed",
		},
		{
			name: "the deploy fails and stops devconfig",
			yaml: serviceYAML,
			stub: func(s *execstub.Stubs, block execstub.Result) {
				s.RegisterLookPath("devenv", devenvBin)
				fails(s, devenvBin, "--skip-update", "apps", "deploy", "--with-deps", ".")
				s.RegisterAnyTimes(execstub.Exact("./scripts/shell-wrapper.sh", "devconfig.sh"), block)
			},
			wantErr: "Failed to deploy current application into devenv",
		},
		{
			name:                        "devconfig after the deploy fails",
			yaml:                        cliYAML,
			requireDevconfigAfterDeploy: true,
			stub: func(s *execstub.Stubs, block execstub.Result) {
				ok(s, "make", "build")
				fails(s, "./scripts/shell-wrapper.sh", "devconfig.sh")
			},
			wantErr: "Failed to run devconfig: it failed",
		},
		{
			name:       "the post-deploy script fails",
			yaml:       cliYAML,
			postDeploy: true,
			stub: func(s *execstub.Stubs, block execstub.Result) {
				okDevconfig(s)
				ok(s, "make", "build")
				fails(s, postDeployPath)
			},
			wantErr: "Failed to run " + postDeployPath,
		},
		{
			name: "the tests fail",
			yaml: cliYAML,
			stub: func(s *execstub.Stubs, block execstub.Result) {
				okDevconfig(s)
				ok(s, "make", "build")
				fails(s, testScript)
			},
			wantErr: "E2E tests failed, or failed to run",
		},
		{
			name:    "devenv.yaml is not valid",
			yaml:    "service: [",
			stub:    func(*execstub.Stubs, execstub.Result) {},
			wantErr: "Failed to parse devenv.yaml",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newRepo(t, tt.yaml)
			if tt.postDeploy {
				writeFile(t, postDeployPath, "#!/bin/sh\n")
			}
			stubs := execstub.NewStubs(t)
			tt.stub(stubs, blockUntilCanceled(t))

			opts := quietOpts()
			opts.RequireDevconfigAfterDeploy = tt.requireDevconfigAfterDeploy
			assert.ErrorContains(t, run(t, stubs, opts), tt.wantErr)
		})
	}
}

func TestRunProvisionsDevenv(t *testing.T) {
	for _, tt := range []struct {
		name   string
		target string
		want   string
	}{
		{"the default target", "", "base"},
		{"a chosen target", "custom", "custom"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newRepo(t, cliYAML)
			stubs := execstub.NewStubs(t)
			stubs.RegisterLookPath("devenv", devenvBin)
			fails(stubs, devenvBin, "--skip-update", "status")
			ok(stubs, "mise", "run", "docker:build")
			ok(stubs, devenvBin, "--skip-update", "destroy")
			ok(stubs, devenvBin, "--skip-update", "provision", "--snapshot-target", tt.want)
			okDevconfig(stubs)
			ok(stubs, "make", "build")
			ok(stubs, testScript)

			assert.NilError(t, run(t, stubs, Options{SkipLocalizer: true, ProvisionTarget: tt.target}))
		})
	}
}

func TestRunKeepsExistingDevenv(t *testing.T) {
	newRepo(t, cliYAML)
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPath("devenv", devenvBin)
	// No stub for a docker build, destroy or provision, so those commands fail the test.
	ok(stubs, devenvBin, "--skip-update", "status")
	okDevconfig(stubs)
	ok(stubs, "make", "build")
	ok(stubs, testScript)

	assert.NilError(t, run(t, stubs, Options{SkipLocalizer: true}))
}

func TestRunProvisionFailureStopsDockerBuild(t *testing.T) {
	newRepo(t, cliYAML)
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPath("devenv", devenvBin)
	fails(stubs, devenvBin, "--skip-update", "status")
	// The build ends when the run cancels it. If the run did not cancel it, it would
	// return before the build ends.
	stubs.Register(execstub.Exact("mise", "run", "docker:build"), blockUntilCanceled(t))
	ok(stubs, devenvBin, "--skip-update", "destroy")
	fails(stubs, devenvBin, "--skip-update", "provision", "--snapshot-target", "base")

	err := run(t, stubs, Options{SkipLocalizer: true})
	assert.ErrorContains(t, err, "Failed to provision devenv")
}

// newDevspaceRepo is a repository for the devspace mode, with a junit report
// that has the given number of failures.
func newDevspaceRepo(t *testing.T, failures string) {
	t.Helper()
	newRepo(t, serviceYAML)
	writeFile(t, "service.yaml", "name: svc\n")
	writeFile(t, "bin/unit-tests.xml", `<testsuites failures="`+failures+`"></testsuites>`)
}

func TestRunDevspace(t *testing.T) {
	newDevspaceRepo(t, "0")
	stubs := execstub.NewStubs(t)
	stubs.RegisterLookPath("devenv", devenvBin)
	ok(stubs, devenvBin, "--skip-update", "status")
	ok(stubs, "make", "devspace")
	ok(stubs, devenvBin, "--skip-update", "apps", "deploy", "--with-deps", "svc")
	ok(stubs, devenvBin, "--skip-update", "apps", "e2e", "--sync-binaries", ".")
	ok(stubs, "cp", "./bin/unit-tests.xml", "/tmp/test-results/")

	assert.NilError(t, run(t, stubs, Options{UseDevspace: true, CI: true}))
}

func TestRunDevspaceFailures(t *testing.T) {
	for _, tt := range []struct {
		name string
		// stub registers the commands after the status of the devenv.
		stub     func(s *execstub.Stubs, block execstub.Result)
		failures string
		wantErr  string
	}{
		{
			name: "the build fails and stops the deploy",
			stub: func(s *execstub.Stubs, block execstub.Result) {
				fails(s, "make", "devspace")
				s.RegisterAnyTimes(
					execstub.Exact(devenvBin, "--skip-update", "apps", "deploy", "--with-deps", "svc"), block)
			},
			failures: "0",
			wantErr:  "Error when building for devspace",
		},
		{
			name: "the deploy fails and stops the build",
			stub: func(s *execstub.Stubs, block execstub.Result) {
				s.RegisterAnyTimes(execstub.Exact("make", "devspace"), block)
				fails(s, devenvBin, "--skip-update", "apps", "deploy", "--with-deps", "svc")
			},
			failures: "0",
			wantErr:  "Failed to deploy svc into devenv",
		},
		{
			name: "the tests fail",
			stub: func(s *execstub.Stubs, block execstub.Result) {
				ok(s, "make", "devspace")
				ok(s, devenvBin, "--skip-update", "apps", "deploy", "--with-deps", "svc")
				ok(s, devenvBin, "--skip-update", "apps", "e2e", "--sync-binaries", ".")
			},
			failures: "2",
			wantErr:  "E2E Tests failed",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newDevspaceRepo(t, tt.failures)
			stubs := execstub.NewStubs(t)
			stubs.RegisterLookPath("devenv", devenvBin)
			ok(stubs, devenvBin, "--skip-update", "status")
			tt.stub(stubs, blockUntilCanceled(t))

			err := run(t, stubs, Options{UseDevspace: true})
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestOptionsFromEnv(t *testing.T) {
	for _, name := range []string{
		"CI", "USE_DEVSPACE", "SKIP_DEVENV_PROVISION", "REQUIRE_DEVCONFIG_AFTER_DEPLOY",
		"SKIP_LOCALIZER", "PROVISION_TARGET",
	} {
		t.Setenv(name, "")
	}
	assert.Equal(t, OptionsFromEnv(), Options{})

	t.Setenv("CI", "true")
	t.Setenv("USE_DEVSPACE", "true")
	t.Setenv("SKIP_DEVENV_PROVISION", "true")
	t.Setenv("REQUIRE_DEVCONFIG_AFTER_DEPLOY", "true")
	t.Setenv("SKIP_LOCALIZER", "true")
	t.Setenv("PROVISION_TARGET", "flagship")
	assert.Equal(t, OptionsFromEnv(), Options{
		CI:                          true,
		UseDevspace:                 true,
		SkipDevenvProvision:         true,
		RequireDevconfigAfterDeploy: true,
		SkipLocalizer:               true,
		ProvisionTarget:             "flagship",
	})

	// Only the value "true" turns a flag on.
	t.Setenv("CI", "1")
	assert.Assert(t, !OptionsFromEnv().CI)
}
