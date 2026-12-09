#!/usr/bin/env bash
# Install dependencies that are required in a machine environment.
# These are usually already installed in a CircleCI docker image.
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
LIB_DIR="$DIR/../lib"
ROOT_DIR="$DIR/../.."

# shellcheck source=../lib/bootstrap.sh
source "$LIB_DIR"/bootstrap.sh

# shellcheck source=../lib/circleci.sh
source "$LIB_DIR"/circleci.sh

# shellcheck source=../lib/devbase.sh
source "$LIB_DIR"/devbase.sh

# shellcheck source=../lib/github.sh
source "$LIB_DIR"/github.sh

# shellcheck source=../lib/logging.sh
source "$LIB_DIR"/logging.sh

# shellcheck source=../lib/mise.sh
source "$LIB_DIR"/mise.sh

# shellcheck source=../lib/shell.sh
source "$LIB_DIR"/shell.sh

# shellcheck source=../lib/version.sh
source "$LIB_DIR"/version.sh

if [[ $OSTYPE == "darwin"* ]]; then
  brew install bash docker gnupg gnu-sed
  # Rosetta is required for awscli installed by mise
  softwareupdate --install-rosetta --agree-to-license
fi

ensure_mise_installed
if circleci_should_install_e2e_tools; then
  miseEnv=e2e
else
  miseEnv=devbase
fi
mise_configure_global_tools_for_env "$miseEnv"
mise_for_env "$miseEnv" trust

if [[ -z $GITHUB_TOKEN ]]; then
  # Minimum amount of tools to install to bootstrap the GitHub token
  mise_for_env "$miseEnv" install --yes github-cli github:getoutreach/ci gojq

  bootstrap_github_token

  if [[ -z $GITHUB_TOKEN ]]; then
    fatal "GitHub token not configured in environment, needed for installing tools via mise."
  fi

  if ([[ $OSTYPE == "darwin"* ]] && ! mise_manages_tool_versions) || ! command_exists go; then
    goVersion="$(version_from_toolversions "$ROOT_DIR" golang)" ||
      fatal "golang version not found in $ROOT_DIR/.tool-versions"
    nodeVersion="$(version_from_toolversions "$ROOT_DIR" nodejs)" ||
      fatal "nodejs version not found in $ROOT_DIR/.tool-versions"
    install_tool_with_mise go "$goVersion"
    install_tool_with_mise node "$nodeVersion"
  fi
fi

if circleci_should_install_e2e_tools; then
  info "E2E mode: skipping broad mise install; installing only tools pinned in mise.e2e.toml"
  mise_install_tools_for_env e2e
else
  info "Installing tools via mise required in machine environment"
  run_mise install --cd "$HOME"

  # Remove the existing yq, if it already exists
  # (usually the Go Version we don't support)
  info "Removing existing Go-based (incompatible) yq"
  sudo rm -f "$(command -v yq)"

  devbaseVersion="$(devbase_cli_version)"
  if devbase_cli_is_tagged_version "$devbaseVersion"; then
    info "Installing devbase CLI $devbaseVersion"
    devbase_install_release "$devbaseVersion" "$HOME/.local/bin" || exit 1
  else
    info "Building devbase $devbaseVersion from source"
    devbase_install_from_source "$HOME/.local/bin"
  fi
  export PATH="$HOME/.local/bin:$PATH"
  # Later steps find the CLI and its shims through BASH_ENV.
  add_local_bin_to_bash_env
fi

if [[ -e /opt/vault ]]; then
  sudo rm -rf /opt/vault
fi
