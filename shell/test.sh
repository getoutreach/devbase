#!/usr/bin/env bash
# Runs tests for the current project.
set -euo pipefail

# DIR is the directory that this scripts lives in.
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"

# shellcheck source=./lib/bootstrap.sh
source "$DIR/lib/bootstrap.sh"

# shellcheck source=./lib/github.sh
source "$DIR/lib/github.sh"

# shellcheck source=./lib/go.sh
source "$DIR/lib/go.sh"

# shellcheck source=./lib/logging.sh
source "$DIR/lib/logging.sh"

# shellcheck source=./lib/mise.sh
source "$DIR/lib/mise.sh"

# shellcheck source=./lib/shell.sh
source "$DIR/lib/shell.sh"

# shellcheck source=./lib/version.sh
source "$DIR/lib/version.sh"

# TEST_FLAGS is an array of flags to pass to `go test`. TEST_FLAGS must
# be a string value. It will be split on spaces.
#
# Why: We need to support importing flags from a string variable, e.g.,
# CircleCI in-line environment variables or contexts.
# shellcheck disable=SC2206
TEST_FLAGS=(${TEST_FLAGS:-})

# TEST_TAGS is an array of tags to pass to `go test -tags`. TEST_TAGS
# must be a string value. It will be split on spaces.
#
# Why: We need to support importing flags from a string variable, e.g.,
# CircleCI in-line environment variables or contexts.
# shellcheck disable=SC2206
TEST_TAGS=(${TEST_TAGS:-})

# TEST_PACKAGES is the packages to test. Defaults to "./...".
# TEST_PACKAGES must be a string value. It will be split on spaces.
#
# If PACKAGE_TO_DEBUG is set, TEST_PACKAGES will be ignored.
#
# Why: We need to support importing flags from a string variable, e.g.,
# CircleCI in-line environment variables or contexts.
# shellcheck disable=SC2206
TEST_PACKAGES=(${TEST_PACKAGES:-"./..."})

# PACKAGE_TO_DEBUG is a package that will be built and run under the
# delve debugger. When set, TEST_PACKAGE will have no effect.
PACKAGE_TO_DEBUG="${PACKAGE_TO_DEBUG:-}"

# BENCH_FLAGS is an array of flags to pass to `go test -bench`.
# BENCH_FLAGS must be a string value. It will be split on spaces.
#
# Why: We need to support importing flags from a string variable, e.g.,
# CircleCI in-line environment variables or contexts.
# shellcheck disable=SC2206
BENCH_FLAGS=(${BENCH_FLAGS:-})

# GO_FLAGS is an array of flags to pass to any go command being ran.
# GO_FLAGS must be a string value. It will be split on spaces.
#
# Why: We need to support importing flags from a string variable, e.g.,
# CircleCI in-line environment variables or contexts.
# shellcheck disable=SC2206
GO_FLAGS=(${GO_FLAGS:-})

# COVER_FLAGS is an array of flags to pass to `go test -cover`.
# COVER_FLAGS must be a string value. It will be split on spaces.
#
# Why: We need to support importing flags from a string variable, e.g.,
# CircleCI in-line environment variables or contexts.
# shellcheck disable=SC2206
COVER_FLAGS=(${COVER_FLAGS:-})

# WITH_COVERAGE is a boolean flag that enables coverage reporting. If
# set at all, a coverage file will be generated during the test. It
# will be outputted to /tmp/coverage.out. When running in CI, this is
# always enabled. If the repository has more than one Go module, only
# the first one writes /tmp/coverage.out and the others write
# /tmp/coverage-<module>.out, so that they do not overwrite it.
WITH_COVERAGE="${WITH_COVERAGE:-}"

# GO_TEST_TIMEOUT is the timeout to pass to `go test -timeout`. If not
# set, no timeout will be passed.
GO_TEST_TIMEOUT="${GO_TEST_TIMEOUT:-}"

# RACE determines if 'go test -race' should be enabled or not. If set to
# 'disabled', race condition testing will not be enabled and the flag
# will not be passed to 'go test'. Defaults to 'enabled'.
RACE="${RACE:-enabled}"

# SHUFFFLE determines if 'go test -shuffle' should be enabled or not. If set to
# 'disabled', test order randomization will not be enabled and the flag will
# not be passed to 'go test'. Note that `-shuffle` is incompatible with test
# caching, so disabling it can result in a substantial speedup in development.
# Defaults to 'enabled' if the version of Go supports it (>=1.17).
SHUFFLE="${SHUFFLE:-enabled}"

# TEST_OUTPUT_FORMAT is the format to pass to gotestsum. If not set,
# the default value of "dots-v2" will be used. If CI is set, the default
# value is "pkgname". If 'TEST_FLAGS' contains '-v', the default value
# is "standard-verbose".
TEST_OUTPUT_FORMAT="${TEST_OUTPUT_FORMAT:-}"

# COMPILE_ONLY determines if test binaries should only be built, not run.
# If set to 'true', they're built with the same flags as a normal run and
# no test results are written. A later run then reuses the build cache.
COMPILE_ONLY="${COMPILE_ONLY:-}"

# repoDir is the base directory of the repository.
repoDir=$(get_repo_directory)

# Generates the Go toolchain string to be used for E2E tests.
# Go 1.25 and later have an issue with code coverage, so we append
# "+auto" so that the `covdata` tool is available.
# See: https://github.com/golang/go/issues/75031
e2e_go_toolchain() {
  local goDir="$1"
  local toolchain
  toolchain="$(grep ^toolchain "$goDir/go.mod" | awk '{print $2}')"
  if [[ -z $toolchain ]]; then
    toolchain="go$(grep ^golang "$repoDir/.tool-versions" | awk '{print $2}')"
  fi
  echo "$toolchain+auto"
}

go_ldflags() {
  echo "-X github.com/getoutreach/go-outreach/v2/pkg/app.Version=testing -X github.com/getoutreach/gobox/pkg/app.Version=testing"
}

# run_go_tests <projectDir> [args...]
#
# Runs Go tests with gotestsum for the given project directory,
# with optional additional arguments.
run_go_tests() {
  local projectDir="$1"
  shift

  # COVER_FLAGS writes /tmp/coverage.out, and the last -coverprofile flag wins.
  local profileFlags=()
  if [[ -n $WITH_COVERAGE && $projectDir != "$coverageDir" ]]; then
    profileFlags+=("-coverprofile=$(go_coverage_profile "$projectDir")")
  fi

  pushd "$projectDir" >/dev/null || fatal "Failed to change directory to $projectDir"
  info "Running go test (${TEST_TAGS[*]}) in $projectDir"
  local exitCode=0

  local junitFile
  if [[ $projectDir == "." ]]; then
    junitFile="$repoDir/bin/unit-tests.xml"
  else
    # Replace path separators with dashes for the junit file name
    local sanitizedDir
    sanitizedDir="$(echo "$projectDir" | tr '/' '-')"
    junitFile="$repoDir/bin/unit-tests-${sanitizedDir}.xml"
  fi

  (
    if [[ ${TEST_TAGS[*]} =~ "or_e2e" ]]; then
      # Workaround from https://github.com/golang/go/issues/75031#issuecomment-3195256688
      local toolchain
      toolchain="$(e2e_go_toolchain "$projectDir")"
      go env -w GOTOOLCHAIN="$toolchain"
      info_sub "Running E2E tests with Go toolchain $toolchain"
    fi
    if [[ $COMPILE_ONLY == "true" ]]; then
      # `-exec true` builds the test binaries without running them
      go test -exec true \
        "${BENCH_FLAGS[@]}" "${COVER_FLAGS[@]}" "${TEST_FLAGS[@]}" \
        -ldflags "$(go_ldflags)" -tags="$test_tags_string" "$@" "${TEST_PACKAGES[@]}"
      exit
    fi
    mise_exec_tool gotestsum --junitfile "$junitFile" --format "$format" -- \
      "${BENCH_FLAGS[@]}" "${COVER_FLAGS[@]}" "${profileFlags[@]}" "${TEST_FLAGS[@]}" \
      -ldflags "$(go_ldflags)" -tags="$test_tags_string" "$@" "${TEST_PACKAGES[@]}"
  ) || exitCode=$?

  if [[ $COMPILE_ONLY == "true" ]]; then
    popd >/dev/null || fatal "Failed to change directory back from $projectDir"
    return $exitCode
  fi

  if in_ci_environment; then
    # Move this to a temporary directory so that we can control
    # what gets uploaded via the store_test_results call
    mv "$junitFile" /tmp/test-results/
  fi

  if [[ $exitCode -ne 0 ]]; then
    error "Tests failed in $projectDir with exit code $exitCode"
    return $exitCode
  fi
  popd >/dev/null || fatal "Failed to change directory back from $projectDir"
}

if in_ci_environment; then
  GOFLAGS+=(-mod=readonly)
  WITH_COVERAGE="true"

  # Ensure that all processes receive the value of GOFLAGS.
  export GOFLAGS
  # Coverage results directory
  mkdir -p /tmp/test-results
fi

# If GO_TEST_TIMEOUT is set, we pass it to `go test` as a timeout.
if [[ -n $GO_TEST_TIMEOUT ]]; then
  TEST_FLAGS+=(-timeout "$GO_TEST_TIMEOUT")
fi

# Catches test dependencies by shuffling tests if the installed Go version supports it
currentver="$(go version | awk '{ print $3 }' | sed 's|go||')"
requiredver="1.17.0"
if [[ "$(printf '%s\n' "$requiredver" "$currentver" | sort -V | head -n1)" == "$requiredver" && $SHUFFLE != "disabled" ]]; then
  TEST_FLAGS+=(-shuffle=on)
fi

# Although we highly encourage all projects to run test with a check for race coditions, teams can
# choose to temporarily disable this option
if [[ $RACE != "disabled" ]]; then
  TEST_FLAGS+=(-race)
fi

# If WITH_COVERAGE is set, we pass flags to 'go test' to enable coverage
# file generation.
if [[ -n $WITH_COVERAGE ]]; then
  COVER_FLAGS+=(-coverpkg=./... -covermode=atomic -coverprofile=/tmp/coverage.out -cover)
fi

testInclude="$(get_repo_directory)/scripts/test.include.sh"
if [[ -e $testInclude ]]; then
  info "Running project specific test file: $testInclude"
  # Why: This is dynamic and can't be parsed
  # shellcheck disable=SC1090
  source "$testInclude"
fi

if [[ "$(git ls-files '*_test.go' | wc -l | tr -d ' ')" -gt 0 ]]; then
  format="dots-v2"
  if in_ci_environment; then
    # When in CI, always use the pkgname format because it's easier to
    # read.
    format="pkgname"
  fi

  # If TEST_OUTPUT_FORMAT is set, we use it instead of the default value.
  if [[ -n $TEST_OUTPUT_FORMAT ]]; then
    format="$TEST_OUTPUT_FORMAT"
  fi

  for flag in "${TEST_FLAGS[@]}"; do
    # If we have -v passed as a test flag, we use the standard-verbose
    # format which is equal to 'go test -v'. Without this, we would
    # silently ignore the flag.
    if [[ $flag == "-v" ]]; then
      format="standard-verbose"
    fi
  done

  # Ensure this exists for tests results, just in case
  mkdir -p "bin"

  # Convert TEST_TAGS into the expected format for `go test -tags`,
  # which is a comma-separated string.
  test_tags_string=$(
    IFS=","
    echo "${TEST_TAGS[*]}"
  )

  if [[ -n $PACKAGE_TO_DEBUG ]]; then
    TESTBIN=$(mktemp)

    # We build the binary ourselves, rather than doing it implicitly via the
    # Delve command line, because the Delve command line doesn't handle our
    # complex linker flags very well right now (v1.7.3).
    go test -c -o "${TESTBIN}" \
      "${BENCH_FLAGS[@]}" "${COVER_FLAGS[@]}" "${TEST_FLAGS[@]}" \
      -ldflags "$(go_ldflags)" -tags="$test_tags_string" "$PACKAGE_TO_DEBUG"

    # We pass along command line args to the executable so you can specify
    # `-test.run <regex>`, `-test.bench <regex>`, etc. if desired.  Try `-help`
    # for more information.
    exec "$DIR/dlv.sh" exec "${TESTBIN}" -- "$@"
  else
    goModDirs="$(go_mod_dirs)"
    coverageDir="${goModDirs%% *}"
    for godir in $goModDirs; do
      run_go_tests "$godir" "$@" || fatal "Tests failed in $godir"
    done
  fi
fi
