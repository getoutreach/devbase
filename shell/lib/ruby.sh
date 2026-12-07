#!/usr/bin/env bash
#
# Ruby helper functions.
# Assumes that logging.sh has been sourced already.

# ruby_github_packages_auth configures bundler and RubyGems to use GitHub
# Packages. It never prints the token, because CI logs are readable by
# everyone who can see the build.
#
# Arguments:
#   $1 - GitHub organization that owns the packages.
#   $2 - Username for the GitHub Packages source.
#   $3 - Token for GitHub Packages.
ruby_github_packages_auth() {
  local org="$1" username="$2" token="$3"

  # Discard the output of bundler. Newer versions of bundler can print the
  # credentials of the source that they configure.
  if ! bundle config "https://rubygems.pkg.github.com/$org" "$username:$token" >/dev/null 2>&1; then
    error "Failed to configure bundler for GitHub Packages"
    return 1
  fi

  # Configure gem access.
  mkdir -p "$HOME/.gem"
  (
    umask 077
    cat >"$HOME/.gem/credentials" <<EOF
---
:github: Bearer $token
EOF
  )
  chmod 0600 "$HOME/.gem/credentials"

  # Do not put the token in the source URL. RubyGems and bundler print
  # source URLs in logs and error messages. Authentication for the GitHub
  # Packages source comes from the bundler config and from the credentials
  # file above.
  cat >"$HOME/.gemrc" <<EOF
---
:backtrace: false
:bulk_threshold: 1000
:sources:
- https://rubygems.org/
- https://rubygems.pkg.github.com/$org
:update_sources: true
:verbose: true
EOF
}
