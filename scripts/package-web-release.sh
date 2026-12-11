#!/usr/bin/env bash
# Run from web/ after the exact-commit production build.
set -euo pipefail
out=$1
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp -a .next/standalone/. "$stage/"
app=$stage
if [[ -f "$stage/web/server.js" ]]; then
  app=$stage/web
  printf 'require("./web/server.js");\n' > "$stage/server.js"
  cp -a public "$stage/public"
fi
cp -a .next/static "$app/.next/static"
cp -a public "$app/public"
test -f "$stage/server.js"
tar -czf "$out" -C "$stage" .
