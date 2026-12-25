#!/usr/bin/env bash
set -euo pipefail

IDIOS_RELEASE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

# GitHub pull_request refs and feature branches are not release tags. Never
# interpolate their slashes into artifact paths or Debian/RPM versions.
idios_release_tag() {
  local candidate="${PIPELINE_RELEASE_TAG:-${GITHUB_REF_NAME:-v${IDIOS_VERSION:-3.2.2}}}"
  if [[ "$candidate" =~ ^v[0-9]+([.][0-9]+)*([+-][0-9A-Za-z.-]+)?$ ]]; then
    printf '%s\\n' "$candidate"
    return
  fi
  local safe="${candidate//[^a-zA-Z0-9.-]/-}"
  while [[ "$safe" == -* ]]; do safe="${safe#-}"; done
  while [[ "$safe" == *- ]]; do safe="${safe%-}"; done
  [[ -n "$safe" ]] || safe=preview
  printf 'v0.0.0-%s\\n' "$safe"
}

idios_prepare_target() {
  local target="${1:?target required}"
  export CGO_ENABLED=1
  case "$target" in
    linux-amd64|linux-arm64)
      export CC=gcc
      command -v gcc >/dev/null 2>&1 || { sudo apt-get update && sudo apt-get install -y gcc; }
      ;;
    darwin-amd64|darwin-arm64)
      export CC=clang
      command -v clang >/dev/null 2>&1 || { echo "Xcode Command Line Tools (clang) are required." >&2; exit 1; }
      ;;
    # The shared workflow provisions MSYS2 and runs both release commands in
    # the matching "msys2 {0}" shell. Do not run pacman -Syu here: a runtime
    # upgrade terminates the active MSYS2 shell.
    windows-amd64)
      [[ "${MSYSTEM:-}" == "UCRT64" ]] || {
        echo "windows-amd64 requires the MSYS2 UCRT64 shell (msystem: UCRT64)." >&2
        exit 1
      }
      command -v gcc >/dev/null 2>&1 || {
        echo "UCRT64 GCC is not on PATH; use msys2/setup-msys2@v2 with mingw-w64-ucrt-x86_64-gcc." >&2
        exit 1
      }
      export CC=gcc
      ;;
    windows-arm64)
      [[ "${MSYSTEM:-}" == "CLANGARM64" ]] || {
        echo "windows-arm64 requires the MSYS2 CLANGARM64 shell (msystem: CLANGARM64)." >&2
        exit 1
      }
      command -v clang >/dev/null 2>&1 || {
        echo "CLANGARM64 Clang is not on PATH; use msys2/setup-msys2@v2 with mingw-w64-clang-aarch64-clang." >&2
        exit 1
      }
      export CC=clang
      ;;
    *) echo "Unknown release target: $target" >&2; exit 2 ;;
  esac

  if [[ -n "${GITHUB_ENV:-}" ]]; then
    printf 'CC=%s\nCGO_ENABLED=1\n' "$CC" >> "$GITHUB_ENV"
  fi
}

idios_prepare_web() {
  command -v node >/dev/null 2>&1 || { echo "Node.js 22+ is required." >&2; exit 1; }
  corepack enable
  corepack prepare pnpm@9.15.4 --activate
  (cd "$IDIOS_RELEASE_ROOT/clients/web" && pnpm install --no-frozen-lockfile && pnpm run build)
}

idios_build_binary() {
  local target="${1:?target required}"
  local release_tag
  release_tag="$(idios_release_tag)"
  local version="${release_tag#v}"
  local suffix=""
  local ldflags='-s -w'
  [[ "$target" == windows-* ]] && suffix='.exe' && ldflags="$ldflags -linkmode external -extldflags=-static"
  mkdir -p "$IDIOS_RELEASE_ROOT/dist"
  (cd "$IDIOS_RELEASE_ROOT" && go build -tags=embed_web -trimpath \
    -ldflags="$ldflags -X idios/clients/cli.Version=$version -X idios/internal/updater.Version=$version" \
    -o "dist/idios${suffix}" ./cmd/idios)
  (cd "$IDIOS_RELEASE_ROOT/cmd/idios-desktop" && GOTOOLCHAIN=auto go mod tidy && GOTOOLCHAIN=auto go build -tags=production -trimpath \
    -ldflags="$ldflags -X main.appVersion=$version" \
    -o "$IDIOS_RELEASE_ROOT/dist/idios-desktop${suffix}" .)
}

idios_verify_target() {
  local target="${1:?target required}"
  idios_prepare_target "$target"
  cd "$IDIOS_RELEASE_ROOT"
  go mod download
  idios_prepare_web
  # Enforce formatting on Go sources changed by this PR/commit. The repository
  # currently contains older files outside gofmt; making a packaging-only change
  # reformat every legacy file would add unrelated churn to the release branch.
  local base_ref="${IDIOS_BASE_SHA:-HEAD^}"
  local changed_go_files=""
  if git rev-parse --verify "${base_ref}^{commit}" >/dev/null 2>&1; then
    # Compare against the actual merge base, not a particular parent number.
    # PR branches can be synchronized with main using ordinary two-parent merge
    # commits whose first parent is the feature branch, not main.
    changed_go_files="$(git diff --name-only --diff-filter=ACMRT "${base_ref}...HEAD" -- '*.go')"
  else
    changed_go_files="$(git diff-tree --no-commit-id --name-only -r HEAD -- '*.go')"
  fi
  if [[ -n "$changed_go_files" ]]; then
    local unformatted
    unformatted="$(printf '%s\n' "$changed_go_files" | while IFS= read -r file; do
      [[ -f "$file" ]] && gofmt -l "$file"
    done)"
    if [[ -n "$unformatted" ]]; then
      echo "Changed Go files need gofmt:" >&2
      printf '%s\n' "$unformatted" >&2
      while IFS= read -r file; do
        [[ -n "$file" ]] && gofmt -d "$file"
      done <<< "$unformatted"
      exit 1
    fi
  fi
  go test ./...
  go vet ./...
  # The desktop shell is a separate Go module. Resolve its own checksum graph
  # before running tests; the root module's go mod download does not populate
  # the nested module's go.sum (notably the Wails v3 module checksum).
  (cd "$IDIOS_RELEASE_ROOT/cmd/idios-desktop" && GOTOOLCHAIN=auto go mod tidy && GOTOOLCHAIN=auto go test ./...)
  idios_build_binary "$target"
  local suffix=""
  [[ "$target" == windows-* ]] && suffix='.exe'
  local release_tag="${PIPELINE_RELEASE_TAG:-${GITHUB_REF_NAME:-v${VERSION:-3.2.2}}}"
  IDIOS_EXPECT_VERSION="${release_tag#v}" IDIOS_BIN="dist/idios${suffix}" sh ./scripts/smoke-platform.sh
}
