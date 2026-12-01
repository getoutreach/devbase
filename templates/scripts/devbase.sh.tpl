#!/usr/bin/env bash
# This script ensures we have a copy of devbase
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
libDir="$DIR/../.bootstrap"
lockfile="$DIR/../stencil.lock"
serviceYaml="$DIR/../service.yaml"

# lock_devbase_version prints the version of the devbase module from a
# stencil.lock file. The file is generated, so every module is a
# "- name:" line followed by "url:" and "version:" lines.
lock_devbase_version() {
  awk '
    /^[[:space:]]*-[[:space:]]+name:/ {
      isDevbase = ($0 ~ /name:[[:space:]]*github\.com\/getoutreach\/devbase[[:space:]]*$/)
    }
    isDevbase && /^[[:space:]]+version:/ {
      sub(/^[[:space:]]+version:[[:space:]]*/, "")
      sub(/[[:space:]]+$/, "")
      print
      exit
    }
  ' "$1"
}

# devbase_replacement prints the path that service.yaml replaces the devbase
# module with, from the top-level "replacements:" map.
devbase_replacement() {
  awk -v q="'" '
    /^replacements:/ { inReplacements = 1; next }
    /^[^[:space:]#]/ { inReplacements = 0 }
    inReplacements {
      line = $0
      gsub(/"/, "", line)
      gsub(q, "", line)
      if (line ~ /^[[:space:]]+github\.com\/getoutreach\/devbase:/) {
        sub(/^[^:]*:[[:space:]]*/, "", line)
        sub(/[[:space:]]+#.*$/, "", line)
        sub(/[[:space:]]+$/, "", line)
        print line
        exit
      }
    }
  ' "$1"
}

# Use the version of devbase from stencil
version=$(lock_devbase_version "$lockfile")
if [[ -z $version ]]; then
  echo "Could not find the version of github.com/getoutreach/devbase in $lockfile" >&2
  exit 1
fi
existingVersion=$(cat "$libDir/.version" 2>/dev/null || true)

if [[ ! -e $libDir ]] || [[ $existingVersion != "$version" ]] || [[ ! -e "$libDir/.version" ]]; then
  rm -rf "$libDir"

  if [[ $version == "local" ]]; then
    # If we're using a local version, we should use ln
    # to map the local devbase into the bootstrap dir

    path=$(devbase_replacement "$serviceYaml")
    absolute_path=$(realpath "$path")

    ln -sf "$absolute_path" "$libDir"
  else
    git clone -q --single-branch --branch "$version" git@github.com:getoutreach/devbase \
      "$libDir" >/dev/null
    if command -v mise >/dev/null; then
      mise trust --cd "$libDir" --env devbase >/dev/null
    fi
  fi

  echo -n "$version" >"$libDir/.version"
fi

# If we're not using a local version, ensure that service.yaml doesn't exist
# in the library directory. This is because of the repo detection logic
# which looks for the base directory through the existence of that file.
if [[ $version != "local" ]]; then
  if [[ -e "$libDir/service.yaml" ]]; then
    rm "$libDir/service.yaml"
  fi
fi
