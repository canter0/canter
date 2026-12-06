import type { NextRequest } from "next/server";

export const dynamic = "force-dynamic";

// The installer answers with a POSIX sh script tailored to the origin it was
// served from: loopback hosts get the locally built binary so
// `curl | sh` works against a dev server, public hosts get the GitHub
// release tarball (with a `go install` fallback).
function requestOrigin(request: NextRequest): string {
  const proto = request.headers.get("x-forwarded-proto")?.split(",")[0]?.trim() ?? request.nextUrl.protocol.replace(/:$/, "");
  const host = request.headers.get("host") ?? request.nextUrl.host;
  return `${proto}://${host}`;
}

function isLoopbackOrigin(origin: string): boolean {
  try {
    const hostname = new URL(origin).hostname.toLowerCase();
    return hostname === "localhost" || hostname.endsWith(".localhost") || hostname === "127.0.0.1" || hostname === "::1";
  } catch {
    return false;
  }
}

export function GET(request: NextRequest) {
  const origin = requestOrigin(request);
  const loopback = isLoopbackOrigin(origin);
  const script = `#!/bin/sh
# Canter CLI installer — ${origin}/install
set -eu

ORIGIN=${JSON.stringify(origin)}
INSTALL_DIR="\${CANTER_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  darwin|linux) ;;
  *) echo "canter: unsupported operating system: $OS" >&2; exit 1 ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *) echo "canter: unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

mkdir -p "$INSTALL_DIR"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT INT TERM

${loopback
    ? `curl -fsSL "$ORIGIN/install/bin?os=$OS&arch=$ARCH" -o "$TMP/canter"`
    : `if curl -fsSL "https://github.com/canter0/canter-cli/releases/latest/download/canter_\${OS}_\${ARCH}.tar.gz" -o "$TMP/canter.tar.gz"; then
  tar -xzf "$TMP/canter.tar.gz" -C "$TMP"
else
  echo "canter: no release archive found for \${OS}/\${ARCH}." >&2
  echo "canter: install with Go instead: go install github.com/canter0/canter-cli/cmd/canter@latest" >&2
  exit 1
fi`}

if [ ! -f "$TMP/canter" ]; then
  echo "canter: downloaded archive did not contain the CLI binary" >&2
  exit 1
fi
chmod 755 "$TMP/canter"
mv "$TMP/canter" "$INSTALL_DIR/canter"

case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Add the CLI to your PATH:  export PATH=\\"$INSTALL_DIR:\\$PATH\\"" ;;
esac

"$INSTALL_DIR/canter" version
`;
  return new Response(script, {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "no-store",
    },
  });
}
