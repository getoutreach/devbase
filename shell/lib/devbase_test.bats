#!/usr/bin/env bash

bats_require_minimum_version 1.5.0

bats_load_library "bats-support/load.bash"
bats_load_library "bats-assert/load.bash"

load logging.sh
load shell.sh
load devbase.sh
load test_helper.sh

setup() {
  # Isolate the binary cache per test so a stubbed build never collides
  # with a real cached binary.
  DEVBASE_CACHED_BINARY_STORAGE_PATH="$(mktempdir devbase-cache-XXXXXX)"
  export DEVBASE_CACHED_BINARY_STORAGE_PATH
  # devbase_build_from_source cds into the tree root, so it must exist.
  FAKE_TREE="$BATS_TEST_TMPDIR/tree"
  mkdir -p "$FAKE_TREE/one" "$FAKE_TREE/two"
}

teardown() {
  rm -rf "$DEVBASE_CACHED_BINARY_STORAGE_PATH"
  unset DEVBASE_CACHED_BINARY_STORAGE_PATH
}

@test "devbase_cli_version is local when run from devbase's own repo" {
  run devbase_cli_version
  assert_success
  assert_output "local"
}

@test "devbase_tree_root is this repository's own root" {
  run devbase_tree_root
  assert_success
  assert_output "$(cd "$BATS_TEST_DIRNAME/../.." && pwd)"
}

@test "devbase_cli_version reads .version from a fake .bootstrap-style tree" {
  fake_tree="$(mktempdir devbase-cli-test-XXXXXX)"
  echo -n "v2.40.0" >"$fake_tree/.version"

  # Simulate running from a consumer repo's .bootstrap by stubbing both
  # functions so that the tree root and the repo root differ.
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$fake_tree"; }
  get_repo_directory() { echo "/some/other/consumer/repo"; }

  run devbase_cli_version
  assert_success
  assert_output "v2.40.0"

  rm -rf "$fake_tree"
}

@test "devbase_cli_is_tagged_version accepts release and rc tags only" {
  run devbase_cli_is_tagged_version "v2.40.0"
  assert_success
  run devbase_cli_is_tagged_version "v2.41.0-rc.1"
  assert_success
  run devbase_cli_is_tagged_version "local"
  assert_failure
}

@test "devbase_cli_binary uses an exact version match" {
  fake_bin_dir="$(mktempdir devbase-cli-fakebin-XXXXXX)"
  cat >"$fake_bin_dir/devbase" <<'EOF'
#!/usr/bin/env bash
echo "devbase version v2.41.0"
EOF
  chmod +x "$fake_bin_dir/devbase"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "$fake_bin_dir/devbase"; }

  run devbase_cli_binary "v2.41.0"
  assert_success
  assert_output "$fake_bin_dir/devbase"

  rm -rf "$fake_bin_dir"
}

@test "devbase_cli_binary rejects a substring-only version match" {
  fake_bin_dir="$(mktempdir devbase-cli-fakebin-XXXXXX)"
  cat >"$fake_bin_dir/devbase" <<'EOF'
#!/usr/bin/env bash
echo "devbase version v2.41.0-rc.1"
EOF
  chmod +x "$fake_bin_dir/devbase"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "$fake_bin_dir/devbase"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_cli_download_release() { echo "downloaded-instead"; }

  run devbase_cli_binary "v2.41.0"
  assert_success
  assert_output "downloaded-instead"

  rm -rf "$fake_bin_dir"
}

# make_git_repo creates $repo with one commit at a fixed time.
make_git_repo() {
  repo="$(mktempdir devbase-version-XXXXXX)"
  export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_AUTHOR_DATE="2026-03-01T12:00:00Z"
  export GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com GIT_COMMITTER_DATE="$GIT_AUTHOR_DATE"
  # Ignore the user's git config: signing settings make `git tag` prompt.
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
  git -C "$repo" init -q
  git -C "$repo" commit -q --allow-empty -m one
}

@test "devbase_version_from_git fails outside a git checkout" {
  run devbase_version_from_git "$(mktempdir devbase-version-XXXXXX)"
  assert_failure
  assert_output ""
}

@test "devbase_version_from_git uses v0.0.0 when there are no tags" {
  make_git_repo
  run devbase_version_from_git "$repo"
  assert_success
  assert_output --regexp '^v0\.0\.0-20260301120000-[0-9a-f]{12}$'
}

@test "devbase_version_from_git echoes the tag when HEAD is on it" {
  make_git_repo
  git -C "$repo" tag v1.2.3
  run devbase_version_from_git "$repo"
  assert_success
  assert_output "v1.2.3"
}

@test "devbase_version_from_git bumps the patch after a release tag" {
  make_git_repo
  git -C "$repo" tag v1.2.3
  git -C "$repo" commit -q --allow-empty -m two
  run devbase_version_from_git "$repo"
  assert_success
  assert_output --regexp '^v1\.2\.4-0\.20260301120000-[0-9a-f]{12}$'
}

@test "devbase_version_from_git extends a prerelease tag" {
  make_git_repo
  git -C "$repo" tag v1.3.0-rc.1
  git -C "$repo" commit -q --allow-empty -m two
  run devbase_version_from_git "$repo"
  assert_success
  assert_output --regexp '^v1\.3\.0-rc\.1\.0\.20260301120000-[0-9a-f]{12}$'
}

@test "devbase_version_from_git prefers a release over a prerelease of the same version" {
  make_git_repo
  git -C "$repo" tag v1.3.0-rc.1
  git -C "$repo" tag v1.3.0
  git -C "$repo" commit -q --allow-empty -m two
  run devbase_version_from_git "$repo"
  assert_success
  assert_output --regexp '^v1\.3\.1-0\.'
}

@test "devbase_version_from_git marks a dirty tree" {
  make_git_repo
  git -C "$repo" tag v1.2.3
  echo x >"$repo/new"
  run devbase_version_from_git "$repo"
  assert_success
  assert_output "v1.2.3+dirty"
}

@test "devbase_build_from_source sets gobox's app.Version when a version is known" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "/fake/go"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_version_from_git() { echo "v9.9.9"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  go() { echo "$*" >"$BATS_TEST_TMPDIR/args"; }

  run devbase_build_from_source "$BATS_TEST_TMPDIR/devbase"
  assert_success
  assert_output ""
  run cat "$BATS_TEST_TMPDIR/args"
  assert_output --partial "-ldflags -X github.com/getoutreach/gobox/pkg/app.Version=v9.9.9"
}

@test "devbase_build_from_source omits ldflags when no version is known" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "/fake/go"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_version_from_git() { return 1; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  go() { echo "$*" >"$BATS_TEST_TMPDIR/args"; }

  run devbase_build_from_source "$BATS_TEST_TMPDIR/devbase"
  assert_success
  run cat "$BATS_TEST_TMPDIR/args"
  refute_output --partial "ldflags"
}

# Regression test: `go run -C` also changed the binary's working
# directory, which broke relative path arguments.
@test "devbase_cli runs the built binary from the caller's own working directory" {
  workdir="$(mktempdir devbase-cli-cwd-XXXXXX)"
  cat >"$workdir/marker.yaml" <<EOF
marker: ok
EOF

  oldpwd="$PWD"
  cd "$workdir" || exit 1
  run devbase_cli yq -r ".marker" marker.yaml
  cd "$oldpwd" || exit 1

  assert_success
  assert_output "ok"

  rm -rf "$workdir"
}

# Stubs a release devbase that logs its arguments and the auth-check setting.
make_logging_devbase() {
  fake_bin="$BATS_TEST_TMPDIR/devbase"
  calls="$BATS_TEST_TMPDIR/calls"
  cat >"$fake_bin" <<EOF
#!/usr/bin/env bash
echo "\$* auth=\${GOBOX_SKIP_VALIDATE_AUTH:-unset}" >>"$calls"
echo "devbase version v2.41.0"
EOF
  chmod +x "$fake_bin"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_cli_version() { echo "v2.41.0"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "$fake_bin"; }
}

@test "devbase_cli never self-updates devbase, and skips the GitHub auth check in CI" {
  make_logging_devbase
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  in_ci_environment() { return 0; }

  run devbase_cli yq
  assert_success
  assert_equal "$(cat "$calls")" $'--skip-update --version auth=true\n--skip-update yq auth=true'
}

@test "devbase_cli never self-updates devbase, and leaves the GitHub auth check outside CI" {
  make_logging_devbase
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  in_ci_environment() { return 1; }

  run devbase_cli yq
  assert_success
  assert_equal "$(cat "$calls")" $'--skip-update --version auth=unset\n--skip-update yq auth=unset'
}

# stub_release_download stubs the platform ($1 is "uname -s", $2 is "uname -m")
# and http_fetch. It serves a release archive holding a fake devbase and the
# release's checksums.txt, and records the requested URLs in
# $BATS_TEST_TMPDIR/urls. Set CHECKSUM_OVERRIDE to serve a wrong checksum.
stub_release_download() {
  local archiveDir="$BATS_TEST_TMPDIR/archive"
  mkdir -p "$archiveDir"
  printf '#!/usr/bin/env bash\necho fake devbase\n' >"$archiveDir/devbase"
  chmod +x "$archiveDir/devbase"
  tar --directory="$archiveDir" --create --gzip --file="$BATS_TEST_TMPDIR/release.tar.gz" devbase

  UNAME_S="$1"
  UNAME_M="$2"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  uname() { if [[ $1 == -s ]]; then echo "$UNAME_S"; else echo "$UNAME_M"; fi; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  http_fetch() {
    echo "$1" >>"$BATS_TEST_TMPDIR/urls"
    if [[ $1 == */checksums.txt ]]; then
      local sum="${CHECKSUM_OVERRIDE:-$(sha256sum "$BATS_TEST_TMPDIR/release.tar.gz" | awk '{ print $1 }')}"
      printf '%s  devbase_2.41.0_linux_amd64.tar.gz\n%s  devbase_2.41.0_darwin_arm64.tar.gz\n' "$sum" "$sum" >"$2"
    else
      cp "$BATS_TEST_TMPDIR/release.tar.gz" "$2"
    fi
  }
}

@test "devbase_cli_download_release installs the release at the shared cache path" {
  stub_release_download Linux x86_64

  run devbase_cli_download_release "v2.41.0"
  assert_success
  assert_output "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/v2.41.0/devbase"
  assert [ -x "$output" ]
  assert_equal "$(cat "$BATS_TEST_TMPDIR/urls")" \
    $'https://github.com/getoutreach/devbase/releases/download/v2.41.0/checksums.txt\nhttps://github.com/getoutreach/devbase/releases/download/v2.41.0/devbase_2.41.0_linux_amd64.tar.gz'
  assert [ "$(find "$(dirname "$output")" -name 'tmp.*' | wc -l)" -eq 0 ]
}

@test "devbase_cli_download_release uses the darwin arm64 release on an Apple silicon Mac" {
  stub_release_download Darwin arm64

  run devbase_cli_download_release "v2.41.0"
  assert_success
  assert_equal "$(tail -n1 "$BATS_TEST_TMPDIR/urls")" \
    "https://github.com/getoutreach/devbase/releases/download/v2.41.0/devbase_2.41.0_darwin_arm64.tar.gz"
}

@test "devbase_cli_download_release fails on a platform without a release" {
  stub_release_download Darwin x86_64

  run devbase_cli_download_release "v2.41.0"
  assert_failure
  assert_output --partial "devbase has no release for darwin/x86_64"
}

@test "devbase_cli_download_release leaves nothing in the cache when the download fails" {
  stub_release_download Linux x86_64
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  http_fetch() { return 1; }

  run devbase_cli_download_release "v2.41.0"
  assert_failure
  assert_output --partial "failed to download devbase v2.41.0"
  assert [ ! -e "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/v2.41.0/devbase" ]
  assert [ "$(find "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/v2.41.0" -name 'tmp.*' | wc -l)" -eq 0 ]
}

@test "devbase_cli_download_release rejects an archive that does not match checksums.txt" {
  stub_release_download Linux x86_64
  CHECKSUM_OVERRIDE="$(printf '0%.0s' {1..64})"

  run devbase_cli_download_release "v2.41.0"
  assert_failure
  assert_output --partial "the checksum of devbase_2.41.0_linux_amd64.tar.gz does not match checksums.txt"
  assert [ ! -e "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/v2.41.0/devbase" ]
}

@test "devbase_checksum_matches falls back to shasum without sha256sum" {
  printf 'archive' >"$BATS_TEST_TMPDIR/a.tar.gz"
  printf 'abc123  a.tar.gz\n' >"$BATS_TEST_TMPDIR/checksums.txt"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  command_exists() { [[ $1 != sha256sum ]]; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  shasum() { echo "abc123  $3"; }

  run devbase_checksum_matches "$BATS_TEST_TMPDIR/a.tar.gz" "$BATS_TEST_TMPDIR/checksums.txt"
  assert_success
}

@test "devbase_cli_download_release rejects an archive that is not a tar file" {
  stub_release_download Linux x86_64
  echo "<html>proxy error</html>" >"$BATS_TEST_TMPDIR/release.tar.gz"

  run devbase_cli_download_release "v2.41.0"
  assert_failure
  assert_output --partial "failed to extract devbase v2.41.0"
  assert [ ! -e "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/v2.41.0/devbase" ]
}

@test "devbase_cli_binary uses a cached release without downloading" {
  cached="$(cached_binary_path devbase v2.41.0)"
  mkdir -p "$(dirname "$cached")"
  printf '#!/usr/bin/env bash\n' >"$cached"
  chmod +x "$cached"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { fail "find_tool should not run"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_cli_download_release() { fail "download should not run"; }

  run devbase_cli_binary "v2.41.0"
  assert_success
  assert_output "$cached"
}

@test "devbase_install_from_source fails without go" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { return 1; }

  run devbase_install_from_source "$BATS_TEST_TMPDIR/bin"
  assert_failure
  assert_output --partial "using dev version of devbase, needs go installed"
}

@test "devbase_install_from_source installs devbase and the yq and tomlq shims" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "/fake/go"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  go() { echo "built" >"$3"; }

  run devbase_install_from_source "$BATS_TEST_TMPDIR/bin"
  assert_success
  assert_equal "$(cat "$BATS_TEST_TMPDIR/bin/devbase")" "built"
  assert [ -x "$BATS_TEST_TMPDIR/bin/yq" ]
  assert [ -x "$BATS_TEST_TMPDIR/bin/tomlq" ]
}

@test "devbase_install_release links the cached release and installs the yq and tomlq shims" {
  cached="$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/v2.41.0/devbase"
  mkdir -p "$(dirname "$cached")"
  echo "release" >"$cached"
  chmod +x "$cached"

  run devbase_install_release v2.41.0 "$BATS_TEST_TMPDIR/bin"
  assert_success
  assert_equal "$(readlink "$BATS_TEST_TMPDIR/bin/devbase")" "$cached"
  assert [ -x "$BATS_TEST_TMPDIR/bin/yq" ]
  assert [ -x "$BATS_TEST_TMPDIR/bin/tomlq" ]
}

@test "devbase_install_release keeps the link when the binary is the link itself" {
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  echo "release" >"$BATS_TEST_TMPDIR/real"
  ln -s "$BATS_TEST_TMPDIR/real" "$BATS_TEST_TMPDIR/bin/devbase"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_cli_binary() { echo "$BATS_TEST_TMPDIR/bin/devbase"; }

  run devbase_install_release v2.41.0 "$BATS_TEST_TMPDIR/bin"
  assert_success
  assert_equal "$(cat "$BATS_TEST_TMPDIR/bin/devbase")" "release"
}

@test "devbase_install_release installs nothing when the release cannot be found" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_cli_binary() { return 1; }

  run devbase_install_release v2.41.0 "$BATS_TEST_TMPDIR/bin"
  assert_failure
  assert [ ! -e "$BATS_TEST_TMPDIR/bin" ]
}

@test "devbase_build_from_source fails with a message when the build fails" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  go() { return 1; }

  run devbase_build_from_source "$BATS_TEST_TMPDIR/devbase"
  assert_failure
  assert_output --partial "failed to build devbase from"
}

# Why: a version manager's go shim picks its Go version from the cwd.
@test "devbase_build_from_source finds and runs go from the source tree" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "$PWD" >"$BATS_TEST_TMPDIR/find_tool_pwd"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  go() { echo "$PWD" >"$BATS_TEST_TMPDIR/pwd"; }

  cd "$BATS_TEST_TMPDIR" || exit 1
  run devbase_build_from_source "$BATS_TEST_TMPDIR/devbase"
  assert_success
  assert_equal "$(cat "$BATS_TEST_TMPDIR/find_tool_pwd")" "$(devbase_tree_root)"
  assert_equal "$(cat "$BATS_TEST_TMPDIR/pwd")" "$(devbase_tree_root)"
}

@test "devbase_build_from_source puts the directory of the go found by find_tool on PATH" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  find_tool() { echo "/fake/mise/go/bin/go"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  go() { echo "$PATH" >"$BATS_TEST_TMPDIR/path"; }

  run devbase_build_from_source "$BATS_TEST_TMPDIR/devbase"
  assert_success
  assert_equal "$(cut -d: -f1 "$BATS_TEST_TMPDIR/path")" "/fake/mise/go/bin"
}

# stub_go_git stubs `go` and `git` for devbase_cached_source_binary. `git`
# reports the commit $2 (default "deadbeefcafe") and, if $3 is set, a dirty
# tree with that diff. `go build -o <path>` creates an empty executable at
# <path> and counts calls in the file $1.
stub_go_git() {
  local build_count_file="$1"
  local rev="${2:-deadbeefcafe}"
  local dirty_diff="${3:-}"
  [[ -e $build_count_file ]] || echo 0 >"$build_count_file"

  # shellcheck disable=SC2317 # Why: called indirectly as a stub.
  go() {
    local out=""
    local prev=""
    for arg in "$@"; do
      if [[ $prev == "-o" ]]; then
        out="$arg"
      fi
      prev="$arg"
    done
    echo "$(($(cat "$BUILD_COUNT_FILE") + 1))" >"$BUILD_COUNT_FILE"
    touch "$out"
    chmod +x "$out"
  }

  # shellcheck disable=SC2317 # Why: called indirectly as a stub.
  devbase_version_from_git() { return 1; }

  # shellcheck disable=SC2317 # Why: called indirectly as a stub.
  git() {
    case "$3" in
    rev-parse) echo "$REV" ;;
    status) [[ -n $DIRTY_DIFF ]] && echo " M some-file" ;; # empty -> a clean working tree.
    diff) echo "$DIRTY_DIFF" ;;
    ls-files) : ;; # no untracked files in these stubs.
    esac
  }

  BUILD_COUNT_FILE="$build_count_file"
  REV="$rev"
  DIRTY_DIFF="$dirty_diff"
  export BUILD_COUNT_FILE REV DIRTY_DIFF
}

@test "devbase_cached_source_binary builds once and reuses the cached binary on a second call" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE"; }
  local build_count_file="$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  stub_go_git "$build_count_file"

  first="$(devbase_cached_source_binary)"
  second="$(devbase_cached_source_binary)"

  assert_equal "$first" "$second"
  assert_equal "$(cat "$build_count_file")" "1"
}

@test "devbase_cached_source_binary rebuilds when the source tree's commit changes" {
  local build_count_file="$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  stub_go_git "$build_count_file"

  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE/one"; }
  first="$(devbase_cached_source_binary)"

  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE/two"; }
  stub_go_git "$build_count_file" "differentcommit"
  second="$(devbase_cached_source_binary)"

  assert_not_equal "$first" "$second"
  assert_equal "$(cat "$build_count_file")" "2"
}

# Regression test: two different uncommitted edits at the same commit
# used to share one cache key, so the second edit reused the first
# edit's stale binary.
@test "devbase_cached_source_binary rebuilds when uncommitted changes differ at the same commit" {
  local build_count_file="$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE"; }

  stub_go_git "$build_count_file" "deadbeefcafe" "diff content A"
  first="$(devbase_cached_source_binary)"

  stub_go_git "$build_count_file" "deadbeefcafe" "diff content B"
  second="$(devbase_cached_source_binary)"

  assert_not_equal "$first" "$second"
  assert_equal "$(cat "$build_count_file")" "2"
}

@test "devbase_cached_source_binary reuses the cached binary for identical uncommitted changes" {
  local build_count_file="$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE"; }

  stub_go_git "$build_count_file" "deadbeefcafe" "same diff content"
  first="$(devbase_cached_source_binary)"
  second="$(devbase_cached_source_binary)"

  assert_equal "$first" "$second"
  assert_equal "$(cat "$build_count_file")" "1"
}

@test "devbase_cli builds once and reuses the cached binary across calls" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_cli_version() { echo "local"; }
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE"; }
  local build_count_file="$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  stub_go_git "$build_count_file"

  run devbase_cli yq
  assert_success
  run devbase_cli yq
  assert_success

  assert_equal "$(cat "$build_count_file")" "1"
}

@test "devbase_cached_source_binary builds into a temporary file and leaves only the cached binary" {
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$FAKE_TREE"; }
  stub_go_git "$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_build_from_source() {
    echo "$1" >"$BATS_TEST_TMPDIR/build_target"
    touch "$1"
  }

  cached="$(devbase_cached_source_binary)"

  assert_not_equal "$(cat "$BATS_TEST_TMPDIR/build_target")" "$cached"
  assert [ -x "$cached" ]
  assert_equal "$(ls "$(dirname "$cached")")" "$(basename "$cached")"
}

@test "devbase_cached_source_binary rebuilds on every call when go.mod has a local replace" {
  tree="$(mktempdir devbase-external-XXXXXX)"
  printf 'module x\n\nreplace github.com/getoutreach/gobox => ../gobox\n' >"$tree/go.mod"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$tree"; }
  local build_count_file="$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"
  stub_go_git "$build_count_file"

  first="$(devbase_cached_source_binary)"
  second="$(devbase_cached_source_binary)"

  assert_equal "$first" "$second"
  assert_equal "$(cat "$build_count_file")" "2"
  rm -rf "$tree"
}

@test "devbase_cached_source_binary uses separate binaries for different trees with external inputs" {
  tree_a="$(mktempdir devbase-external-XXXXXX)"
  tree_b="$(mktempdir devbase-external-XXXXXX)"
  for t in "$tree_a" "$tree_b"; do
    printf 'module x\n\nreplace github.com/getoutreach/gobox => ../gobox\n' >"$t/go.mod"
  done
  stub_go_git "$DEVBASE_CACHED_BINARY_STORAGE_PATH/count"

  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$tree_a"; }
  first="$(devbase_cached_source_binary)"
  # shellcheck disable=SC2329 # Why: called indirectly as a stub.
  devbase_tree_root() { echo "$tree_b"; }
  second="$(devbase_cached_source_binary)"

  assert_not_equal "$first" "$second"
  rm -rf "$tree_a" "$tree_b"
}

@test "devbase_tree_has_external_build_inputs detects a go.work in a parent directory" {
  tree="$(mktempdir devbase-external-XXXXXX)"
  mkdir -p "$tree/devbase"
  echo "module x" >"$tree/devbase/go.mod"

  run devbase_tree_has_external_build_inputs "$tree/devbase"
  assert_failure

  touch "$tree/go.work"
  run devbase_tree_has_external_build_inputs "$tree/devbase"
  assert_success

  GOWORK=off run devbase_tree_has_external_build_inputs "$tree/devbase"
  assert_failure
  rm -rf "$tree"
}

@test "devbase_version_from_git ignores a deleted service.yaml" {
  make_git_repo
  echo "name: devbase" >"$repo/service.yaml"
  git -C "$repo" add service.yaml
  git -C "$repo" commit -q -m two
  git -C "$repo" tag v1.2.3
  rm "$repo/service.yaml"

  run devbase_version_from_git "$repo"
  assert_success
  assert_output "v1.2.3"

  echo x >"$repo/new"
  run devbase_version_from_git "$repo"
  assert_output "v1.2.3+dirty"
}

# touch_days_ago sets the modification time of the given path to the given
# number of days ago. BSD date has -v, and GNU date has -d, which on BSD sets
# the system clock, so BSD syntax goes first.
touch_days_ago() {
  local days="$1" path="$2"
  touch -t "$(date -v-"${days}"d +%Y%m%d%H%M 2>/dev/null || date -d "$days days ago" +%Y%m%d%H%M)" "$path"
}

@test "devbase_prune_cached_binaries removes only entries older than the limit" {
  for name in devbase-src devbase; do
    base="$DEVBASE_CACHED_BINARY_STORAGE_PATH/$name"
    mkdir -p "$base/old" "$base/new"
    touch "$base/old/$name" "$base/new/$name"
    touch_days_ago 30 "$base/old"
  done
  # The cache of the latest release tag lives next to the release directories.
  touch "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/latest-release"

  run devbase_prune_cached_binaries
  assert_success
  for name in devbase-src devbase; do
    base="$DEVBASE_CACHED_BINARY_STORAGE_PATH/$name"
    assert [ ! -e "$base/old" ]
    assert [ -e "$base/new/$name" ]
  done
  assert [ -e "$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase/latest-release" ]
}

@test "devbase_prune_cached_binaries honors the age limit variable and its older name" {
  base="$DEVBASE_CACHED_BINARY_STORAGE_PATH/devbase"
  mkdir -p "$base/old"
  touch_days_ago 30 "$base/old"

  DEVBASE_BINARY_CACHE_MAX_AGE_DAYS=60 run devbase_prune_cached_binaries
  assert [ -e "$base/old" ]
  DEVBASE_SOURCE_CACHE_MAX_AGE_DAYS=60 run devbase_prune_cached_binaries
  assert [ -e "$base/old" ]
  DEVBASE_BINARY_CACHE_MAX_AGE_DAYS=7 DEVBASE_SOURCE_CACHE_MAX_AGE_DAYS=60 run devbase_prune_cached_binaries
  assert [ ! -e "$base/old" ]
}
