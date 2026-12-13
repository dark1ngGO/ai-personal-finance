#!/usr/bin/env bash
set -euo pipefail

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
mode=${1:-verify}
export GOTOOLCHAIN=local
export GOWORK=off
export GOPROXY=off
export GIT_OPTIONAL_LOCKS=0

die() {
  printf 'verify: %s\n' "$*" >&2
  exit 1
}

run() {
  printf '\n> %s\n' "$*"
  "$@" || {
    code=$?
    printf 'verify: %s failed (exit %s)\n' "$*" "$code" >&2
    exit "$code"
  }
}

case "$mode" in
  test|lint|format|verify) ;;
  *) die "usage: verify.sh [test|lint|format|verify]" ;;
esac
test "$#" -le 1 || die "too many arguments"

# Resolve relative TMPDIR from frontend before any tool can create a cache there.
if [[ "$mode" != format ]]; then
  temp_parent=${TMPDIR:-/tmp}
  temp_root=$(cd -- "$root/frontend" && CDPATH= cd -- "$temp_parent" && pwd -P) ||
    die "cannot resolve temporary parent: $temp_parent"
  export TMPDIR="$temp_root"
fi

for tool in go gofmt node npm shasum; do
  command -v "$tool" >/dev/null || die "missing $tool. See README.md and run make setup-dev."
done
if [[ "$mode" == lint || "$mode" == verify ]]; then
  command -v golangci-lint >/dev/null || die "missing golangci-lint 2.16.0. See README.md."
  version=$(golangci-lint version --short) || die "cannot read golangci-lint version"
  [[ "$version" == 2.16.0 ]] || die "expected golangci-lint 2.16.0, found $version"
fi

cd -- "$root/frontend"
stamp=node_modules/.finance-dependencies.sha256
[[ -f "$stamp" && -f node_modules/.package-lock.json ]] ||
  die "frontend dependencies are missing or unverified. Run make setup-dev."
actual=$(shasum -a 256 package.json package-lock.json node_modules/.package-lock.json) ||
  die "cannot fingerprint frontend dependencies"
[[ "$actual" == "$(cat "$stamp")" ]] ||
  die "frontend manifests or installed lock changed. Run make setup-dev."
if ! npm ls --all --include=dev >/dev/null; then
  die "frontend dependency tree is inconsistent. Run make setup-dev."
fi

if [[ "$mode" == format ]]; then
  (cd -- "$root/backend" && run gofmt -w .)
  run npm run format
  exit 0
fi

workspace=$(mktemp -d "$temp_root/finance-verify.XXXXXXXX") ||
  die "cannot create temporary workspace in: $temp_root"
cleanup() {
  local status=$?
  if ! rm -rf -- "$workspace"; then
    printf 'verify: could not clean temporary workspace %s\n' "$workspace" >&2
    if [[ "$status" == 0 ]]; then
      status=1
    fi
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir -- "$workspace/frontend"
tar --exclude='./node_modules' --exclude='./dist' --exclude='./coverage' -cf - . |
  tar -xf - -C "$workspace/frontend" ||
  die "cannot copy frontend inputs to the temporary workspace"
ln -s -- "$root/frontend/node_modules" "$workspace/frontend/node_modules"
cd -- "$workspace/frontend"

if [[ "$mode" == lint || "$mode" == verify ]]; then
  (
    cd -- "$root/backend"
    unformatted=$(gofmt -l .) || die "gofmt could not check backend"
    [[ -z "$unformatted" ]] || die "gofmt required for: $unformatted"
    run go vet -mod=readonly ./...
    run golangci-lint run --modules-download-mode=readonly
  )
  run npm run lint
  run npm run format:check
  run npm run typecheck
fi

if [[ "$mode" == test || "$mode" == verify ]]; then
  (cd -- "$root/backend" && run go test -mod=readonly ./...)
  run npm test
fi

if [[ "$mode" == verify ]]; then
  run npm run build -- --outDir "$workspace/build"
fi
