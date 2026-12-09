#!/usr/bin/env bash
# Sets up Github Packages for a variety of languages.
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
LIB_DIR="${DIR}/../../lib"

# shellcheck source=../../lib/asdf.sh
source "${LIB_DIR}/asdf.sh"

# shellcheck source=../../lib/bootstrap.sh
source "${LIB_DIR}/bootstrap.sh"

# shellcheck source=../../lib/github.sh
source "${LIB_DIR}/github.sh"

# shellcheck source=../../lib/logging.sh
source "${LIB_DIR}/logging.sh"

# shellcheck source=../../lib/metrics.sh
source "${LIB_DIR}/metrics.sh"

# shellcheck source=../../lib/docker/authn/ghcr.sh
source "${LIB_DIR}/docker/authn/ghcr.sh"

# Can't use app token for GitHub Packages
GITHUB_PACKAGES_TOKEN="$(github_pat_from_ci)"

# Allow setting for using static auth
if [[ -z ${GITHUB_USERNAME:-} ]]; then
  # See: https://docs.github.com/en/developers/apps/building-github-apps/authenticating-with-github-apps#http-based-git-access-by-an-installation
  GITHUB_USERNAME="x-access-token"
fi

# TODO: Replace this with box config when CI has access.
ORG=getoutreach

# ruby_auth_needed determines if the repo needs GitHub Packages access for Ruby.
# The Ruby gRPC client builds and publishes with it. A repo that uses private
# gems for another reason sets GITHUB_PACKAGES_RUBY=true to opt in. When
# service.yaml cannot be read, it returns true to keep the previous behavior.
ruby_auth_needed() {
  if [[ ${GITHUB_PACKAGES_RUBY:-} == "true" ]]; then
    return 0
  fi

  local grpcClients
  if ! grpcClients="$("$YQ" -r '.arguments.grpcClients // [] | .[]' <"$(get_service_yaml)" 2>/dev/null)"; then
    return 0
  fi

  grep -qx "ruby" <<<"$grpcClients"
}

# Setup Ruby Authentication if bundle exists and the repo needs it.
if ruby_auth_needed && asdf_shim_activated bundle --version; then
  info_sub "💎 Ruby"
  # Configure bundler access. Discard the output of bundler. Newer versions of
  # bundler can print the credentials of the source that they configure.
  if ! bundle config set --global "https://rubygems.pkg.github.com/$ORG" "$GITHUB_USERNAME:$GITHUB_PACKAGES_TOKEN" >/dev/null 2>&1; then
    warn "Failed to configure bundler for GitHub Packages"
  fi

  # Configure gem access
  mkdir -p "$HOME/.gem"
  cat >"$HOME/.gem/credentials" <<EOF
---
:github: Bearer $GITHUB_PACKAGES_TOKEN
EOF

  chmod 0600 "$HOME/.gem/credentials"

  # RubyGems only sends basic auth taken from the source URL, so the URL must
  # contain the token. RubyGems redacts the password in its output. Do not run
  # `gem sources -l` here, it prints the raw URL.
  cat >"$HOME/.gemrc" <<EOF
---
:backtrace: false
:bulk_threshold: 1000
:sources:
- https://rubygems.org/
- https://$GITHUB_USERNAME:$GITHUB_PACKAGES_TOKEN@rubygems.pkg.github.com/$ORG
:update_sources: true
:verbose: true
EOF
fi

if asdf_shim_activated npm --version; then
  info_sub "Node.js"
  # Do not remove the empty newline, this ensures we never write to the same line
  # as something else.
  cat >>"$HOME/.npmrc" <<EOF

//npm.pkg.github.com/:_authToken=$GITHUB_PACKAGES_TOKEN
@$ORG:registry=https://npm.pkg.github.com
EOF
fi

info_sub "Docker"

GITHUB_TOKEN="$GITHUB_PACKAGES_TOKEN" ghcr_auth "$ORG"

# Best-effort report of PAT rate-limit usage to Datadog.
GITHUB_TOKEN="$GITHUB_PACKAGES_TOKEN" report_gh_rate_limit_to_datadog pat consumer:github_packages
