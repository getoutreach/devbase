#!/usr/bin/env bash
# Ensures mise lockfiles lock exactly the tool versions their configs
# request, with a url and checksum per platform. That covers the
# repository's mise.lock and, in devbase, the env lockfiles it ships
# (mise.<env>.lock). See `devbase lint mise-lock`.

# Why: Used by the script that calls us
# shellcheck disable=SC2034
extensions=(toml lock)

# mise_lock_env_configs lists the mise env configs devbase ships.
mise_lock_env_configs=(mise.devbase.toml mise.e2e.toml)

linter() {
  local config
  local configs=()

  for config in "${mise_lock_env_configs[@]}"; do
    if [[ -f $config ]]; then
      configs+=("$config")
    fi
  done

  # Some repositories have a mise.toml but no mise.lock yet.
  if [[ -f mise.lock ]]; then
    configs+=(mise.toml)
  fi

  if [[ ${#configs[@]} -eq 0 ]]; then
    return 0
  fi

  run_command "mise-lock" "$DIR/cli.sh" lint mise-lock "${configs[@]}" || return 1
}

formatter() {
  true # No formatter for this linter
}
