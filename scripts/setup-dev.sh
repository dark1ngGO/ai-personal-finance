#!/usr/bin/env bash
set -eu

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
cd -- "$root"
export GOTOOLCHAIN=local
export GOWORK=off

die() {
  printf 'setup-dev: %s\n' "$*" >&2
  exit 1
}

for tool in git go gofmt node npm shasum golangci-lint; do
  command -v "$tool" >/dev/null || die "missing $tool. See README.md for installation."
done
version=$(golangci-lint version --short) || die "cannot read golangci-lint version"
[[ "$version" == 2.16.0 ]] || die "expected golangci-lint 2.16.0, found $version"
go_version=$(go env GOVERSION)
[[ "$go_version" =~ ^go1\.27\.([0-9]+)$ ]] && [[ "${BASH_REMATCH[1]}" -ge 4 ]] ||
  die "expected Go 1.27.4 or newer patch in the 1.27 series, found $go_version"
node -e 'const [major, minor] = process.versions.node.split(".").map(Number); process.exit(major === 24 && minor >= 15 ? 0 : 1)' ||
  die "expected Node 24.15.0 or a newer release of Node 24"
[[ "$(npm --version)" == 11.* ]] || die "expected npm 11"

configure_hook=true
case "$#:$*" in
  0:) ;;
  1:--no-hook) configure_hook=false ;;
  *) die "usage: setup-dev.sh [--no-hook]" ;;
esac

check_hook_configuration() {
  if configured=$(git config --get-all core.hooksPath); then
    [[ "$configured" == .githooks && "$(git config --local --get-all core.hooksPath)" == .githooks ]] ||
      die "core.hooksPath already configured. Review git config --show-origin --get-all core.hooksPath."
  else
    [[ "$?" == 1 ]] || die "cannot inspect core.hooksPath"
    for hook in "$(git rev-parse --git-path hooks)"/*; do
      case "$hook" in
        *.sample) continue ;;
      esac
      if [[ -f "$hook" || -L "$hook" ]]; then
        die "existing hook $hook would be displaced. Review it before activation."
      fi
    done
  fi
  [[ -x .githooks/pre-commit ]] || die ".githooks/pre-commit is missing or not executable"
  for hook in .githooks/*; do
    [[ "$hook" == .githooks/pre-commit ]] || die "unexpected hook file $hook"
  done
}

if "$configure_hook"; then
  check_hook_configuration
fi

(cd -- "$root/backend" && go mod download)
(
  cd -- "$root/frontend"
  npm ci --include=dev --engine-strict
  npm ls --all --include=dev >/dev/null
  shasum -a 256 package.json package-lock.json node_modules/.package-lock.json > node_modules/.finance-dependencies.sha256
)
if "$configure_hook"; then
  check_hook_configuration
  if [[ "${configured:-}" != .githooks ]]; then
    git config --local core.hooksPath .githooks
  fi
  printf 'setup-dev: local core.hooksPath=.githooks\n'
fi
printf 'setup-dev: dependencies ready\n'
