#!/usr/bin/env bash
# This script ensures we have a copy of devbase
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
libDir="$DIR/../.bootstrap"
lockfile="$DIR/../stencil.lock"
serviceYaml="$DIR/../service.yaml"
devbaseRepo="getoutreach/devbase"
# cacheDir is where devbase binaries are cached. It must match
# DEVBASE_CACHED_BINARY_STORAGE_PATH in shell/lib/shell.sh, and binDir must
# match cached_binary_path there, so that this script and the devbase shell
# library share cached releases. This script cannot source that library,
# because it runs before .bootstrap exists. The library prunes old entries
# (devbase_prune_cached_binaries), so this script does not.
cacheDir="$HOME/.outreach/.cache/devbase"
binDir="$cacheDir/devbase"
latestMarker="$binDir/latest-release"
# latestTTLMinutes is how long a resolved latest release tag is reused before
# asking GitHub again, so that a normal run needs no network access.
latestTTLMinutes=1440

# latest_release_tag echoes the highest stable (non-prerelease) release tag of
# devbase, as found in the git remote. Prerelease tags contain a "-".
latest_release_tag() {
  local ref tag
  while read -r _ ref; do
    tag="${ref#refs/tags/}"
    if [[ $tag != *-* && $tag != *'^{}' ]]; then
      echo "$tag"
      return
    fi
  done < <(git ls-remote --tags --sort=-v:refname "https://github.com/$devbaseRepo" 'refs/tags/v[0-9]*')
}

# resolve_latest_release_tag echoes the latest stable release tag of devbase.
# It reuses the tag it last found for latestTTLMinutes, and falls back to an
# expired one when it cannot reach GitHub.
resolve_latest_release_tag() {
  # An empty marker is a write in progress, so it never counts as fresh.
  if [[ -s $latestMarker && -n "$(find "$latestMarker" -mmin "-$latestTTLMinutes" 2>/dev/null)" ]]; then
    cat "$latestMarker"
    return
  fi

  local tag
  tag="$(latest_release_tag || true)"
  if [[ -n $tag ]]; then
    mkdir -p "$binDir"
    printf '%s' "$tag" >"$latestMarker"
    echo "$tag"
  elif [[ -s $latestMarker ]]; then
    # Refresh the marker, so that an unreachable GitHub is not retried on
    # every run.
    touch "$latestMarker"
    cat "$latestMarker"
  else
    echo "Failed to find the latest devbase release" >&2
    return 1
  fi
}

# download fetches a URL into a file, retrying a few times because release
# downloads from GitHub fail now and then. The download tools print their own
# errors, so the HTTP status ends up in the log. A partial download is never
# left behind at the destination.
download() {
  local url="$1" dest="$2"
  local attempt maxAttempts=5
  local tmp="$dest.$$.tmp"

  for ((attempt = 1; attempt <= maxAttempts; attempt++)); do
    if command -v busybox >/dev/null; then
      busybox wget --quiet --output-document "$tmp" "$url" && break
    elif command -v wget >/dev/null; then
      wget --no-verbose --output-document "$tmp" "$url" && break
    elif command -v curl >/dev/null; then
      curl --fail --location --silent --show-error --output "$tmp" "$url" && break
    else
      echo "No download tool found (looked for busybox, wget, curl)" >&2
      return 1
    fi

    rm -f "$tmp"
    if ((attempt < maxAttempts)); then
      echo "Download of $url failed (attempt $attempt of $maxAttempts), retrying" >&2
      sleep $((attempt * 5))
    fi
  done

  if [[ ! -e $tmp ]]; then
    return 1
  fi
  mv "$tmp" "$dest"
}

# checksum_matches succeeds if the sha256 of the given file is the one that
# the given checksums file lists for the file's name.
checksum_matches() {
  local file="$1" sums="$2"
  local expected actual
  expected="$(awk -v name="${file##*/}" '$2 == name { print $1 }' "$sums")"
  if command -v sha256sum >/dev/null; then
    actual="$(sha256sum "$file" | awk '{ print $1 }')"
  else
    actual="$(shasum -a 256 "$file" | awk '{ print $1 }')"
  fi
  [[ -n $expected && $expected == "$actual" ]]
}

# install_release downloads the devbase release with the given tag, and
# installs its binary at the given path. It prints why it failed, and leaves
# nothing at the path if it fails.
install_release() {
  local tag="$1"
  local bin="$2"

  local platform arch
  platform="$(uname -s | awk '{print tolower($0)}')"
  case "$platform/$(uname -m)" in
  linux/x86_64) arch=amd64 ;;
  linux/aarch64 | darwin/arm64) arch=arm64 ;;
  *)
    echo "devbase has no release for $platform/$(uname -m)" >&2
    return 1
    ;;
  esac

  local archive="devbase_${tag#v}_${platform}_${arch}.tar.gz"
  local baseURL="https://github.com/$devbaseRepo/releases/download/$tag"

  # Extract into a temporary directory, so that a failed or concurrent run
  # never leaves or runs a partial binary.
  mkdir -p "$binDir/$tag"
  local tmp
  tmp="$(mktemp -d "$binDir/$tag/tmp.XXXXXX")"
  local ok=1
  # Fetch the small checksums file first, so that a release without its
  # assets fails before the archive is downloaded.
  if ! download "$baseURL/checksums.txt" "$tmp/checksums.txt" ||
    ! download "$baseURL/$archive" "$tmp/$archive"; then
    echo "Failed to download devbase $tag ($baseURL)" >&2
  elif ! checksum_matches "$tmp/$archive" "$tmp/checksums.txt"; then
    echo "The checksum of $archive does not match checksums.txt" >&2
  elif ! tar --directory="$tmp" --extract --file="$tmp/$archive" devbase ||
    ! mv "$tmp/devbase" "$bin"; then
    echo "Failed to extract devbase $tag from $archive" >&2
  else
    ok=0
  fi
  rm -rf "$tmp"
  return "$ok"
}

# devbase_cli echoes the path to the latest release of the devbase CLI,
# downloading it if it is not cached. A release can be tagged before its
# assets are uploaded, so if the download fails, it uses the most recently
# built stable release in the cache instead, and keeps using that one for
# latestTTLMinutes.
devbase_cli() {
  local tag
  tag="$(resolve_latest_release_tag)" || return 1

  local bin="$binDir/$tag/devbase"
  if [[ -x $bin ]] || install_release "$tag" "$bin"; then
    echo "$bin"
    return
  fi

  local candidate candidateTag fallback=""
  for candidate in "$binDir"/*/devbase; do
    candidateTag="${candidate%/devbase}"
    candidateTag="${candidateTag##*/}"
    # Skip prereleases, which the cache holds when other repositories pin
    # them. This mirrors is_prerelease_version in shell/lib/version.sh.
    [[ $candidateTag == *-* ]] && continue
    if [[ -x $candidate ]] && [[ -z $fallback || $candidate -nt $fallback ]]; then
      fallback="$candidate"
    fi
  done
  if [[ -z $fallback ]]; then
    return 1
  fi

  tag="${fallback%/devbase}"
  tag="${tag##*/}"
  echo "Using the cached devbase $tag instead" >&2
  printf '%s' "$tag" >"$latestMarker"
  echo "$fallback"
}

# get_field_from_yaml reads a field from a yaml file via a JIT-downloaded
# devbase CLI.
get_field_from_yaml() {
  local field="$1"
  local file="$2"

  local cli
  cli="$(devbase_cli)" || return 1
  GOBOX_SKIP_VALIDATE_AUTH=true "$cli" --skip-update yq -r "$field" "$file"
}

# Use the version of devbase from stencil
version=$(get_field_from_yaml '.modules[] | select(.name == "github.com/getoutreach/devbase") | .version' "$lockfile")
existingVersion=$(cat "$libDir/.version" 2>/dev/null || true)

if [[ ! -e $libDir ]] || [[ $existingVersion != "$version" ]] || [[ ! -e "$libDir/.version" ]]; then
  rm -rf "$libDir"

  if [[ $version == "local" ]]; then
    # If we're using a local version, we should use ln
    # to map the local devbase into the bootstrap dir

    path=$(get_field_from_yaml '.replacements["github.com/getoutreach/devbase"]' "$serviceYaml")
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
