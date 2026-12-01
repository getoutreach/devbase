#!/usr/bin/env bats
# Not needed for tests:
# - SC2155: Declare and assign separately to avoid masking return values.
# shellcheck disable=SC2155

load ../shell/lib/test_helper.sh

bats_load_library "bats-support/load.bash"
bats_load_library "bats-assert/load.bash"

setup() {
  setup_command_stubs
  # The bootstrap must not download anything.
  stub_command curl "must not be called" 1
  stub_command wget "must not be called" 1
  stub_command busybox "must not be called" 1
  # `mise trust` would change the mise state of the machine running the test.
  stub_command mise ""

  PROJECT="$(mktempdir devbase-bootstrap-script-XXXXXX)"
  mkdir -p "$PROJECT/scripts"
  cp "$BATS_TEST_DIRNAME/devbase.sh" "$PROJECT/scripts/devbase.sh"

  # A fake devbase repository, served in place of git@github.com:getoutreach/devbase.
  REMOTE="$PROJECT/remote"
  git init --quiet --initial-branch=main "$REMOTE"
  git -C "$REMOTE" -c user.name=test -c user.email=test@devbase.test \
    commit --quiet --allow-empty --message "feat: initial commit"
  git -C "$REMOTE" tag v2.40.0
  export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
  export GIT_CONFIG_COUNT=1
  export GIT_CONFIG_KEY_0="url.$REMOTE.insteadOf"
  export GIT_CONFIG_VALUE_0="git@github.com:getoutreach/devbase"
}

teardown() {
  teardown_command_stubs
  rm -rf "$PROJECT"
}

# write_lock VERSION writes a stencil.lock that has the devbase module at VERSION.
write_lock() {
  cat >"$PROJECT/stencil.lock" <<EOF
version: v1.47.0
modules:
    - name: github.com/getoutreach/stencil-base
      url: https://github.com/getoutreach/stencil-base
      version: v0.9.0
    - name: github.com/getoutreach/devbase
      url: https://github.com/getoutreach/devbase
      version: $1
    - name: github.com/getoutreach/stencil-golang
      url: https://github.com/getoutreach/stencil-golang
      version: v1.2.3
files:
    - name: scripts/devbase.sh
      template: scripts/devbase.sh.tpl
      module: github.com/getoutreach/devbase
EOF
}

@test "devbase.sh checks out the devbase version from stencil.lock without downloading anything" {
  write_lock v2.40.0

  run "$PROJECT/scripts/devbase.sh"
  assert_success

  assert_equal "$(cat "$PROJECT/.bootstrap/.version")" "v2.40.0"
  assert_stub_call_count curl 0
  assert_stub_call_count wget 0
  assert_stub_call_count busybox 0
}

@test "devbase.sh links the replacement from service.yaml for a local devbase" {
  write_lock local
  mkdir -p "$PROJECT/local-devbase"
  cat >"$PROJECT/service.yaml" <<EOF
name: example
replacements:
  github.com/getoutreach/stencil-golang: ../stencil-golang
  "github.com/getoutreach/devbase": '$PROJECT/local-devbase' # use the checkout
other: value
EOF

  run "$PROJECT/scripts/devbase.sh"
  assert_success

  assert_equal "$(realpath "$PROJECT/.bootstrap")" "$(realpath "$PROJECT/local-devbase")"
  assert_stub_call_count curl 0
}

@test "devbase.sh fails when stencil.lock has no devbase module" {
  cat >"$PROJECT/stencil.lock" <<EOF
version: v1.47.0
modules:
    - name: github.com/getoutreach/stencil-base
      url: https://github.com/getoutreach/stencil-base
      version: v0.9.0
EOF

  run "$PROJECT/scripts/devbase.sh"
  assert_failure
  assert_output --partial "Could not find the version of github.com/getoutreach/devbase"
}
