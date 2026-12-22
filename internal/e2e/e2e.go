// Copyright 2022 Outreach Corporation. All Rights Reserved.

// Description: This is the e2e runner for the devenv.

// Package e2e runs the end-to-end tests of a repository against a devenv.
package e2e

import (
	"context"
	"encoding/xml"
	"go/build"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/getoutreach/devbase/v2/internal/e2e/config"
	"github.com/getoutreach/gobox/pkg/box"
	githubauth "github.com/getoutreach/gobox/pkg/cli/github"
	"github.com/getoutreach/gobox/pkg/exec"
	"github.com/getoutreach/gobox/pkg/set"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"
)

// flagship is the name of the flagship.
const flagship = "flagship"

// junitTestResultPath path to test results after we run (devenv apps e2e).
const junitTestResultPath = "./bin/unit-tests.xml"

// postDeployScript is the script that the e2e runner runs after it deploys
// the application, when the repository has it.
const postDeployScript = "scripts/devenv/post-e2e-deploy.sh"

// devenvAlreadyExists contains message when devenv exists.
const devenvAlreadyExists = "Re-using existing cluster, this may lead to a non-reproducible failure/success. " +
	"To ensure a clean operation, run `devenv destroy` before running tests"

// osStdInOutErr is a helper function to use the os stdin/out/err.
func osStdInOutErr(c *exec.Cmd) *exec.Cmd {
	c.Stdin = os.Stdin
	return osStdOutErr(c)
}

// osStdOutErr is a helper function to use the os stdout/err.
func osStdOutErr(c *exec.Cmd) *exec.Cmd {
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c
}

// runner runs the commands of the e2e runner with an exec.Exec, and
// finds devenv.
type runner struct {
	// ex runs the commands.
	ex exec.Exec

	// opts has the settings of the run.
	opts Options

	// mu guards devenvPath.
	mu sync.Mutex

	// devenvPath is the cached path to the devenv binary.
	devenvPath string
}

// buildDependenciesList builds a list of dependencies by cloning them
// and appending them to the list. Deduplication is done and returned
// is a flat list of all of the dependencies of the initial root
// application who's dependency list was provided.
func buildDependenciesList(ctx context.Context, conf *box.Config) ([]string, error) {
	deps := make(set.Set[string])

	dc, err := config.FromFile("devenv.yaml")
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse devenv.yaml")
	}

	for _, d := range dc.GetAllDependencies() {
		if err := grabDependencies(ctx, conf, deps, d); err != nil {
			return nil, err
		}
	}

	return deps.Slice(), nil
}

// findDependenciesInRepo finds the dependencies in a repository
// at all of the possible paths.
func findDependenciesInRepo(ctx context.Context, conf *box.Config, serviceName string) (set.Set[string], error) {
	possibleFiles := []string{"devenv.yaml", "noncompat-service.yaml", "service.yaml"}
	gh, err := githubauth.NewClient()
	if err != nil {
		return nil, err
	}

	var dc *config.Devenv
	for _, f := range possibleFiles {
		dc, err = config.FromGitHub(ctx, conf, serviceName, gh, f)
		if err != nil {
			continue // we continue to the next file, err is logged in getConfig
		}

		// We found a file, stop looking
		break
	}

	if dc == nil {
		log.Warn().Str("service", serviceName).
			Msgf("Failed to find any of the following %v, will not try to calculate dependencies of this service", possibleFiles)
		return make(set.Set[string]), nil
	}

	// We deploy just required transitive dependencies
	deps := set.Of(dc.Dependencies.Required...)

	return deps, nil
}

// grabDependencies traverses the dependency tree by calculating
// it on the fly via git cloning of the dependencies. Passed in
// is a hash map used to prevent infinite recursion and de-duplicate
// dependencies. New dependencies are inserted into the provided hash-map.
func grabDependencies(ctx context.Context, conf *box.Config, deps set.Set[string], serviceName string) error {
	// We special case this here to ensure we don't fail on deps that haven't updated
	// their dependency yet.
	if serviceName == flagship {
		serviceName = "outreach"
	}

	// Skip if we've already been downloaded
	if deps.Contains(serviceName) {
		return nil
	}

	log.Info().Str("dep", serviceName).Msg("Resolving dependency")

	// Find the dependencies of this repo
	foundDeps, err := findDependenciesInRepo(ctx, conf, serviceName)
	if err != nil {
		return errors.Wrap(err, "failed to grab dependencies")
	}

	// Mark us as resolved to prevent inf dependency resolution
	// when we encounter cyclical dependency.
	deps.Insert(serviceName)

	for d := range foundDeps.All() {
		if err := grabDependencies(ctx, conf, deps, d); err != nil {
			return err
		}
	}

	return nil
}

// provisionNew destroys and re-provisions a devenv.
func (r *runner) provisionNew(ctx context.Context, target string) error {
	devenv, err := r.newDevenvCmd(ctx, "destroy")
	if err != nil {
		return errors.Wrap(err, "Failed to create devenv destroy command")
	}
	//nolint:errcheck // Why: Best effort remove existing cluster
	devenv.Run()

	if err := r.runDevenvPassthrough(ctx, "provision", "--snapshot-target", target); err != nil {
		return errors.Wrap(err, "Failed to provision devenv")
	}

	return nil
}

// runDevconfig executes devconfig command.
func (r *runner) runDevconfig(ctx context.Context) error {
	out, err := r.ex.CommandContext(ctx, "./scripts/shell-wrapper.sh", "devconfig.sh").CombinedOutput()
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}

// shouldRunE2ETests denotes whether or not this needs to actually
// run.
func shouldRunE2ETests() (bool, error) {
	var runEndToEndTests bool

	build.Default.BuildTags = []string{"or_test", "or_e2e"}

	err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if runEndToEndTests {
			// No need to keep walking through files if we've already found one file
			// that requires e2e tests.
			return nil
		}

		if err != nil {
			return err
		}

		if info.IsDir() && path != "." {
			// Skip submodule directories.
			if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
				return filepath.SkipDir
			}
		}

		if info.Mode()&os.ModeSymlink == os.ModeSymlink {
			// Skip symlinks.
			return nil
		}

		if !strings.HasSuffix(path, "_test.go") {
			// Skip all files that aren't go test files.
			return nil
		}

		pkg, err := build.Import(path, filepath.Base(path), build.ImportComment)
		if err != nil {
			// Skip files that are not compatible with current build tags like or_int
			var noGoErr *build.NoGoError
			if errors.As(err, &noGoErr) {
				return nil
			}
			return errors.Wrap(err, "import")
		}

		for _, tag := range pkg.AllTags {
			runEndToEndTests = runEndToEndTests || tag == "or_e2e"
		}

		return nil
	})
	return runEndToEndTests, err
}

// runE2ETestsUsingDevspace uses devspace and binary sync to deploy application. There's no devconfig and docker build.
func (r *runner) runE2ETestsUsingDevspace(ctx context.Context, conf *box.Config) error {
	provisioned, err := r.isDevenvProvisioned(ctx)
	if err != nil {
		return err
	}
	if provisioned {
		log.Info().Msgf(devenvAlreadyExists)
	} else if err := r.provisionDevenv(ctx, conf); err != nil {
		return err
	}

	serviceName, err := config.ReadServiceName()
	if err != nil {
		return err
	}

	// A failure of the build or of the deploy stops the other one.
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		log.Info().Msg("Building binaries for devspace pod")
		return errors.Wrap(
			osStdInOutErr(r.ex.CommandContext(gctx, "make", "devspace")).Run(), "Error when building for devspace")
	})
	g.Go(func() error {
		log.Info().Msgf("Deploying latest stable version of %s application into cluster together with dependencies", serviceName)
		return errors.Wrapf(r.runDevenvPassthrough(gctx, "apps", "deploy", "--with-deps", serviceName),
			"Failed to deploy %s into devenv", serviceName)
	})
	if err := g.Wait(); err != nil {
		return err
	}

	log.Info().Msg("Starting devspace pod and running e2e tests")
	if err := r.runDevenvPassthrough(ctx, "apps", "e2e", "--sync-binaries", "."); err != nil {
		return errors.Wrapf(err, "Failed to run the e2e tests of %s in devenv", serviceName)
	}
	if r.opts.CI {
		// Copy junit report to place where CircleCi expects it
		if err := osStdInOutErr(r.ex.CommandContext(ctx, "cp", junitTestResultPath, "/tmp/test-results/")).Run(); err != nil {
			return errors.Wrap(err, "Unable to copy tests results to CircleCI artifact path")
		}
	}
	testsSuccess, err := parseResultFromJunitReport()
	if err != nil {
		return err
	}
	if !testsSuccess {
		return errors.New("E2E Tests failed")
	}
	log.Info().Msg("E2E Tests succeeded.")
	return nil
}

// parseResultFromJunitReport parses if tests succeeded from junit xml file.
func parseResultFromJunitReport() (bool, error) {
	type Testsuite struct {
		XMLName  xml.Name `xml:"testsuites"`
		Failures int      `xml:"failures,attr"`
	}

	data, err := os.ReadFile(junitTestResultPath)
	if err != nil {
		return false, errors.Wrap(err, "Unable to find e2e tests results")
	}

	var testsuite Testsuite
	err = xml.Unmarshal(data, &testsuite)
	if err != nil {
		return false, errors.Wrap(err, "Unable to parse junit e2e tests results")
	}

	return testsuite.Failures == 0, nil
}

// Run provisions a devenv when needed and runs the end-to-end tests of
// the repository in the current directory. It runs its commands with ex.
func Run(ctx context.Context, ex exec.Exec, opts Options) error {
	conf, err := box.EnsureBoxWithOptions(ctx)
	if err != nil {
		return errors.Wrap(err, "Failed to load box config")
	}

	return (&runner{ex: ex, opts: opts}).run(ctx, conf)
}

// run runs the end-to-end tests of the repository in the current directory.
func (r *runner) run(ctx context.Context, conf *box.Config) error {
	if conf.DeveloperEnvironmentConfig.VaultConfig.Enabled {
		vaultAddr := conf.DeveloperEnvironmentConfig.VaultConfig.Address
		if r.opts.CI {
			vaultAddr = conf.DeveloperEnvironmentConfig.VaultConfig.AddressCI
		}
		log.Info().Str("vault-addr", vaultAddr).Msg("Set Vault Address")
		os.Setenv("VAULT_ADDR", vaultAddr)
	}

	// No or_e2e build tags were found.
	runE2ETests, err := shouldRunE2ETests()
	if err != nil {
		return errors.Wrap(err, "Failed to determine if e2e tests should be run")
	}
	if !runE2ETests {
		log.Info().Msg("found no occurrences of or_e2e build tags, skipping e2e tests")
		return nil
	}

	if r.opts.UseDevspace {
		if err := r.runE2ETestsUsingDevspace(ctx, conf); err != nil {
			return errors.Wrap(err, "Failed to run e2e tests using devspace")
		}
		return nil
	}

	log.Info().Msg("Building dependency tree")

	// Provision a devenv if it doesn't already exist. If it does exist,
	// warn the user their test is no longer potentially reproducible.
	// Allow skipping provision, this is generally only useful for the devenv
	// which uses this framework -- but provisions itself.
	if !r.opts.SkipDevenvProvision {
		if err := r.provisionDevenvIfMissing(ctx, conf); err != nil {
			return err
		}
	}

	dc, err := config.FromFile("devenv.yaml")
	if err != nil {
		return errors.Wrap(err, "Failed to parse devenv.yaml, cannot run e2e tests for this repo")
	}

	if err := r.deployAndConfigure(ctx, dc); err != nil {
		return err
	}

	// If the post-deploy script for e2e exists, run it.
	if _, err := os.Stat(postDeployScript); err == nil {
		log.Info().Msgf("Running %s", postDeployScript)

		if err := osStdInOutErr(r.ex.CommandContext(ctx, postDeployScript)).Run(); err != nil {
			return errors.Wrapf(err, "Failed to run %s", postDeployScript)
		}
	}

	// Allow users to opt out of running localizer
	if !r.opts.SkipLocalizer {
		closer, err := r.runLocalizer(ctx)
		if err != nil {
			return errors.Wrap(err, "Failed to run localizer")
		}
		defer closer(ctx)
	}

	log.Info().Msg("Running e2e tests")
	os.Setenv("TEST_TAGS", "or_test,or_e2e")
	if err := osStdInOutErr(r.ex.CommandContext(ctx, "./.bootstrap/shell/test.sh")).Run(); err != nil {
		return errors.Wrap(err, "E2E tests failed, or failed to run")
	}

	return nil
}

// provisionDevenvIfMissing provisions a devenv, unless one exists. It builds
// the docker image of the application while the devenv is provisioned.
func (r *runner) provisionDevenvIfMissing(ctx context.Context, conf *box.Config) error {
	provisioned, err := r.isDevenvProvisioned(ctx)
	if err != nil {
		return err
	}
	if provisioned {
		log.Info().Msg(devenvAlreadyExists)
		return nil
	}

	// A failure to provision stops the docker build.
	g, gctx := errgroup.WithContext(ctx)

	// Build docker sooner and out of critical path to speed things up.
	// Docker build in devenv apps deploy . will be superfast then.
	g.Go(func() error {
		log.Info().Msg("Starting early docker build")
		if err := r.ex.CommandContext(gctx, "mise", "run", "docker:build").Run(); err != nil {
			log.Warn().Err(err).Msg("Error when running early docker build")
		} else {
			log.Info().Msg("Early docker build finished successfully")
		}
		return nil
	})
	g.Go(func() error { return r.provisionDevenv(gctx, conf) })

	return g.Wait()
}

// deployAndConfigure deploys the application into the devenv, or builds it
// when it is not a service, and runs devconfig.
func (r *runner) deployAndConfigure(ctx context.Context, dc *config.Devenv) error {
	// A failure of one of the commands stops the others.
	g, gctx := errgroup.WithContext(ctx)

	if !r.opts.RequireDevconfigAfterDeploy {
		g.Go(func() error {
			log.Info().Msg("Running devconfig in background")
			if err := r.runDevconfig(gctx); err != nil {
				return errors.Wrap(err, "Failed to run devconfig")
			}
			log.Info().Msg("Running devconfig in background finished")
			return nil
		})
	}

	g.Go(func() error {
		if dc.Service {
			log.Info().Msg("Deploying current application into cluster")
			if err := r.runDevenvPassthrough(gctx, "apps", "deploy", "--with-deps", "."); err != nil {
				return errors.Wrap(err, "Failed to deploy current application into devenv")
			}
			return nil
		}

		// we want to build CLI application so that E2E tests can invoke it
		log.Info().Msg("Building application")
		if err := r.ex.CommandContext(gctx, "make", "build").Run(); err != nil {
			return errors.Wrap(err, "Error building application")
		}
		log.Info().Msg("Build done")
		return nil
	})

	if err := g.Wait(); err != nil {
		return err
	}

	if r.opts.RequireDevconfigAfterDeploy {
		log.Info().Msg("Running devconfig")
		if err := r.runDevconfig(ctx); err != nil {
			return errors.Wrap(err, "Failed to run devconfig")
		}
	}

	return nil
}

// provisionDevenv provisions devenv in correct target based on application dependencies.
func (r *runner) provisionDevenv(ctx context.Context, conf *box.Config) error {
	deps, err := buildDependenciesList(ctx, conf)
	if err != nil {
		return errors.Wrap(err, "Failed to build dependency tree")
	}

	// TODO(jaredallard): outreach specific code
	target := "base"
	if r.opts.ProvisionTarget != "" {
		target = r.opts.ProvisionTarget
	} else if slices.Contains(deps, "outreach") {
		target = flagship
	}

	log.Info().Strs("deps", deps).Str("target", target).Msg("Provisioning devenv")

	if err := r.provisionNew(ctx, target); err != nil {
		return errors.Wrap(err, "Failed to create cluster")
	}
	return nil
}

// isDevenvProvisioned returns whether a devenv exists. It returns an error
// when it cannot run devenv.
func (r *runner) isDevenvProvisioned(ctx context.Context) (bool, error) {
	devenv, err := r.newDevenvCmd(ctx, "status")
	if err != nil {
		return false, errors.Wrap(err, "Failed to create devenv status command")
	}
	return devenv.Run() == nil, nil
}

// findDevenv finds the path to the devenv binary, via mise or PATH.
// It caches the path for future use.
func (r *runner) findDevenv(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.devenvPath != "" {
		return r.devenvPath, nil
	}

	path, err := r.ex.LookPath("devenv")
	if err == nil {
		r.devenvPath = path
		return r.devenvPath, nil
	}

	cmd := r.ex.CommandContext(ctx, "mise", "which", "devenv")
	bPath, err := cmd.Output()
	if err != nil {
		var exitError *exec.ExitError
		if ok := errors.As(err, &exitError); ok {
			return "", errors.Wrapf(err, "mise which devenv failed: %s", string(exitError.Stderr))
		}
		return "", errors.Wrapf(err, "failed to execute mise")
	}

	path = strings.TrimSpace(string(bPath))

	if path == "" {
		return "", errors.New("devenv binary not found in PATH or via mise")
	}

	r.devenvPath = path
	return r.devenvPath, nil
}

// newDevenvCmd creates a new devenv command with the given arguments.
func (r *runner) newDevenvCmd(ctx context.Context, args ...string) (*exec.Cmd, error) {
	devenv, err := r.findDevenv(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "Failed to find devenv binary")
	}
	devenvArgs := append([]string{"--skip-update"}, args...)
	return r.ex.CommandContext(ctx, devenv, devenvArgs...), nil
}

// runDevenvPassthrough runs the devenv command with the given arguments and passes through the output.
func (r *runner) runDevenvPassthrough(ctx context.Context, args ...string) error {
	devenv, err := r.newDevenvCmd(ctx, args...)
	if err != nil {
		return errors.Wrap(err, "Failed to create devenv command")
	}
	return errors.Wrap(osStdInOutErr(devenv).Run(), "Failed to run devenv command")
}
