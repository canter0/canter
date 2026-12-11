#!/usr/bin/env bash
set -euo pipefail
sha=$(git rev-parse HEAD)
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
for name in canter-controlplane canter-static canter-ci-enforcer; do
  binary="$stage/${name/canter-static/canter-static-linux}"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$binary" "./cmd/$name"
  go version -m "$binary" | awk -v sha="$sha" '
    $1 == "build" && $2 == "vcs.revision=" sha { revision = 1 }
    $1 == "build" && $2 == "vcs.modified=false" { clean = 1 }
    END { exit !(revision && clean) }
  '
done
mkdir "$stage/harness" "$stage/deploy"
npm ci --prefix harness --omit=dev --ignore-scripts --no-audit --no-fund
cp -a harness/{runner.mjs,package.json,package-lock.json,node_modules} "$stage/harness/"
cp deploy/{canter-harness.socket,canter-harness@.service,canter-web.service,canter-ci-enforcer.service} "$stage/deploy/"
tar -czf "$1" -C "$stage" .
