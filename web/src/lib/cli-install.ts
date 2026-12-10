// Server-side builders for the hosted install scripts. Only values that pass
// the strict manifest validation below are ever interpolated into shell text.

export const cliSDKPin = "v0.2.0";
export const cliSDKModule = "github.com/canter0/canter-sdk-go";
export const cliReleaseBase = "https://github.com/canter0/canter-cli/releases/download";

export const cliPlatforms = ["darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"] as const;
export type CLIPlatform = (typeof cliPlatforms)[number];

export type CLIReleaseManifest = {
  stable: string;
  releases: Record<string, Record<CLIPlatform, string>>;
};

const cliVersionPattern = /^v\d+\.\d+\.\d+$/;
const cliDigestPattern = /^[0-9a-f]{64}$/;

function validReleaseEntry(value: unknown): value is Record<CLIPlatform, string> {
  if (typeof value !== "object" || value === null) return false;
  for (const platform of cliPlatforms) {
    const digest = (value as Record<string, unknown>)[platform];
    if (typeof digest !== "string" || !cliDigestPattern.test(digest)) return false;
  }
  return true;
}

// parseCLIReleaseManifest validates CANTER_CLI_RELEASES_JSON completely: every
// release key is a strict semver tag and every entry carries a SHA-256 digest
// for each supported platform. Anything else returns null so the route can
// answer 503 instead of emitting a partial script.
export function parseCLIReleaseManifest(raw: string | undefined): CLIReleaseManifest | null {
  if (!raw || !raw.trim()) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (typeof parsed !== "object" || parsed === null) return null;
  const { stable, releases } = parsed as { stable?: unknown; releases?: unknown };
  if (typeof stable !== "string" || !cliVersionPattern.test(stable)) return null;
  if (typeof releases !== "object" || releases === null) return null;
  const checked: Record<string, Record<CLIPlatform, string>> = {};
  for (const [version, entry] of Object.entries(releases as Record<string, unknown>)) {
    if (!cliVersionPattern.test(version) || !validReleaseEntry(entry)) return null;
    checked[version] = entry;
  }
  if (!(stable in checked)) return null;
  return { stable, releases: checked };
}

// buildCLIInstallScript renders the POSIX installer. The release table is
// embedded as data rows the shell reads; no untrusted text reaches code.
export function buildCLIInstallScript(manifest: CLIReleaseManifest): string {
  const table = Object.entries(manifest.releases)
    .flatMap(([version, digests]) => cliPlatforms.map(platform => `${version} ${platform} ${digests[platform]}`))
    .join("\n");
  return `#!/bin/sh
# Canter CLI installer. Downloads a release archive, verifies its SHA-256
# digest, and installs the canter binary into a user-owned directory.
# Usage: curl -fsSL https://canter.dev/install | sh
#        ... | sh -s -- --version vX.Y.Z --install-dir "$HOME/bin"
set -eu

canter_install_dir="\${CANTER_INSTALL_DIR:-}"

usage() {
  echo "usage: install.sh [--version vX.Y.Z] [--install-dir DIR]" >&2
  exit 2
}

main() {
  version="${manifest.stable}"
  install_dir=""
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --version)
        [ "$#" -ge 2 ] || usage
        version="$2"
        shift 2
        ;;
      --version=*)
        version="\${1#--version=}"
        shift
        ;;
      --install-dir)
        [ "$#" -ge 2 ] || usage
        install_dir="$2"
        shift 2
        ;;
      --install-dir=*)
        install_dir="\${1#--install-dir=}"
        shift
        ;;
      *)
        usage
        ;;
    esac
  done
  [ -n "$install_dir" ] || install_dir="$canter_install_dir"
  [ -n "$install_dir" ] || install_dir="$HOME/.local/bin"
  # An absolute path is required so a leading dash or relative walk can never
  # be interpreted as an option or escape the install root.
  case "$install_dir" in
    /*) ;;
    *) echo "canter install: --install-dir must be an absolute path" >&2; exit 1 ;;
  esac

  system=$(uname -s)
  machine=$(uname -m)
  case "$system:$machine" in
    Darwin:arm64) platform="darwin_arm64" ;;
    Darwin:x86_64) platform="darwin_amd64" ;;
    Linux:x86_64) platform="linux_amd64" ;;
    Linux:aarch64|Linux:arm64) platform="linux_arm64" ;;
    *)
      echo "canter install: unsupported platform $system/$machine" >&2
      exit 1
      ;;
  esac

  expected=""
  while IFS=' ' read -r release_version release_platform release_digest; do
    if [ "$release_version" = "$version" ] && [ "$release_platform" = "$platform" ]; then
      expected="$release_digest"
    fi
  done <<CANTER_RELEASES
${table}
CANTER_RELEASES
  if [ -z "$expected" ]; then
    echo "canter install: no release $version for $platform" >&2
    exit 1
  fi

  archive_url="${cliReleaseBase}/$version/canter_\${version#v}_$platform.tar.gz"
  temporary=$(mktemp -t canter-cli.XXXXXX)
  trap 'rm -f "$temporary"' EXIT HUP INT TERM
  curl -fsS --proto '=https' --proto-redir '=https' --tlsv1.2 --connect-timeout 10 --max-time 120 -L --max-redirs 3 -o "$temporary" "$archive_url"

  if command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$temporary" | awk '{print $1}')
  elif command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$temporary" | awk '{print $1}')
  else
    echo "canter install: shasum or sha256sum is required to verify the download" >&2
    exit 1
  fi
  if [ "$actual" != "$expected" ]; then
    echo "canter install: archive digest mismatch for $version/$platform" >&2
    exit 1
  fi

  mkdir -p "$install_dir"
  if [ -L "$install_dir" ] || [ ! -d "$install_dir" ] || [ ! -O "$install_dir" ]; then
    echo "canter install: $install_dir must be a real directory owned by you" >&2
    exit 1
  fi
  if [ -L "$install_dir/canter" ] || [ -d "$install_dir/canter" ]; then
    echo "canter install: refusing to replace $install_dir/canter (not a regular file)" >&2
    exit 1
  fi
  staging=$(mktemp "$install_dir/.canter.XXXXXX")
  trap 'rm -f "$temporary" "$staging"' EXIT HUP INT TERM
  # Only the named member is extracted, as bytes; archive paths are never
  # applied to the filesystem.
  tar -xzOf "$temporary" canter > "$staging"
  if [ ! -s "$staging" ]; then
    echo "canter install: the archive did not contain the canter binary" >&2
    exit 1
  fi
  chmod 755 "$staging"
  mv -f "$staging" "$install_dir/canter"
  trap - EXIT HUP INT TERM
  rm -f "$temporary"
  echo "canter $version installed to $install_dir/canter"
  case ":$PATH:" in
    *":$install_dir:"*) ;;
    *) echo "Note: $install_dir is not on your PATH; run $install_dir/canter directly or add it to PATH." ;;
  esac
  echo "Run: $install_dir/canter login"
}

main "$@"
`;
}

// buildSDKInstallScript renders the Go SDK pinning helper. It writes nothing
// global: `go get` only edits the caller's own go.mod plus Go's caches.
export function buildSDKInstallScript(): string {
  return `#!/bin/sh
# Pins the released Canter Go SDK in the current Go module. Run inside the
# module that should depend on the SDK.
set -eu

main() {
  if ! command -v go >/dev/null 2>&1; then
    echo "canter sdk install: the Go toolchain is required" >&2
    exit 1
  fi
  gomod=$(GOTOOLCHAIN=local GOWORK=off go env GOMOD 2>/dev/null || true)
  case "$gomod" in
    ""|/dev/null|NUL)
      echo "canter sdk install: run inside a Go module (go.mod not found)" >&2
      exit 1
      ;;
  esac
  if [ ! -f "$gomod" ]; then
    echo "canter sdk install: run inside a Go module (go.mod not found)" >&2
    exit 1
  fi
  module=$(awk '$1 == "module" { print $2; exit }' "$gomod")
  echo "Adding ${cliSDKModule} ${cliSDKPin} to \${module} ($gomod); go.mod and go.sum will change."
  GOTOOLCHAIN=local GOWORK=off go get ${cliSDKModule}@${cliSDKPin}
  echo "Pinned ${cliSDKModule} ${cliSDKPin} in $gomod"
}

main "$@"
`;
}

export function cliScriptResponse(body: string, status = 200): Response {
  return new Response(body, {
    status,
    headers: {
      "content-type": "text/plain; charset=utf-8",
      "x-content-type-options": "nosniff",
      "cache-control": "no-store",
    },
  });
}
