// Copyright 2026 Outreach Corporation. All Rights Reserved.

// Description: The settings of the e2e runner, and how it reads them from the environment.

package e2e

import "os"

// Options are the settings of Run.
type Options struct {
	// CI is true when the runner runs in CI.
	CI bool

	// UseDevspace runs the tests in the cluster with devspace. There is
	// no devconfig and no docker build.
	UseDevspace bool

	// SkipDevenvProvision does not provision a devenv. This is only useful
	// for the devenv, which uses this framework but provisions itself.
	SkipDevenvProvision bool

	// RequireDevconfigAfterDeploy runs devconfig after the deploy, and not
	// at the same time.
	RequireDevconfigAfterDeploy bool

	// SkipLocalizer does not run localizer.
	SkipLocalizer bool

	// ProvisionTarget is the target of the devenv to provision. When it is
	// empty, the runner picks one from the dependencies of the application.
	ProvisionTarget string
}

// OptionsFromEnv reads the options from the environment of the process.
func OptionsFromEnv() Options {
	return Options{
		CI:                          envIsTrue("CI"),
		UseDevspace:                 envIsTrue("USE_DEVSPACE"),
		SkipDevenvProvision:         envIsTrue("SKIP_DEVENV_PROVISION"),
		RequireDevconfigAfterDeploy: envIsTrue("REQUIRE_DEVCONFIG_AFTER_DEPLOY"),
		SkipLocalizer:               envIsTrue("SKIP_LOCALIZER"),
		ProvisionTarget:             os.Getenv("PROVISION_TARGET"),
	}
}

// envIsTrue returns whether the environment variable is "true".
func envIsTrue(name string) bool {
	return os.Getenv(name) == "true"
}
