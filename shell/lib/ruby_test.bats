#!/usr/bin/env bats

bats_require_minimum_version 1.5.0

bats_load_library "bats-support/load.bash"
bats_load_library "bats-assert/load.bash"

load logging.sh
load ruby.sh
load test_helper.sh

setup() {
  setup_command_stubs
  originalHome="$HOME"
  HOME="$(mktempdir devbase-ruby-test-XXXXXX)"
  export HOME
}

teardown() {
  rm -rf "$HOME"
  HOME="$originalHome"
  export HOME
  unset originalHome
  teardown_command_stubs
}

@test "ruby_github_packages_auth configures bundler for the organization" {
  stub_command bundle ""

  run ruby_github_packages_auth "example-org" "example-user" "example-token"

  assert_success
  assert_stub_called bundle config https://rubygems.pkg.github.com/example-org example-user:example-token
}

@test "ruby_github_packages_auth does not print the token when bundler prints it" {
  stub_command bundle "configured example-user:example-token"

  run ruby_github_packages_auth "example-org" "example-user" "example-token"

  assert_success
  refute_output --partial "example-token"
}

@test "ruby_github_packages_auth keeps the token out of the gemrc source URL" {
  stub_command bundle ""

  run ruby_github_packages_auth "example-org" "example-user" "example-token"
  assert_success

  run cat "$HOME/.gemrc"
  assert_success
  assert_output --partial "- https://rubygems.pkg.github.com/example-org"
  refute_output --partial "example-token"
}

@test "ruby_github_packages_auth writes the token to the gem credentials file" {
  stub_command bundle ""

  run ruby_github_packages_auth "example-org" "example-user" "example-token"
  assert_success

  run cat "$HOME/.gem/credentials"
  assert_success
  assert_output --partial ":github: Bearer example-token"
}

@test "ruby_github_packages_auth fails without printing the token when bundler fails" {
  stub_command bundle "failed for example-user:example-token" 1

  run ruby_github_packages_auth "example-org" "example-user" "example-token"

  assert_failure
  assert_output --partial "Failed to configure bundler for GitHub Packages"
  refute_output --partial "example-token"
}
