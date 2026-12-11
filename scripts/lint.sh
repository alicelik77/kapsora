#!/bin/sh
# Use the repository's pinned linter and project-selected Go compiler.
set -eu
repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$repo_root"
lint_version=$(tr -d '\r' < .golangci-version)
if ! printf '%s\n' "$lint_version" | awk 'NR != 1 || $0 !~ /^[0-9]+\.[0-9]+\.[0-9]+$/ { bad=1 } END { exit bad }'; then
    printf '%s\n' 'Invalid .golangci-version' >&2
    exit 1
fi

# Resolve automatic project toolchain selection before restricting installation.
go_command=${GO:-go}
go_root=$("$go_command" env GOROOT)
go_version=$("$go_command" env GOVERSION)
go_os=$("$go_command" env GOOS)
go_arch=$("$go_command" env GOARCH)
case "$go_os:$go_arch" in *[!a-z0-9:]*|:*|*:) printf '%s\n' 'Invalid Go platform identifier' >&2; exit 1;; esac
if ! printf '%s\n' "$go_version" | grep -Eq '^go[0-9]+\.[0-9]+(\.[0-9]+)?([a-z]+[0-9]+)?$'; then
    printf '%s\n' 'Unsupported Go version identifier' >&2
    exit 1
fi
go_suffix=
if [ "$go_os" = windows ]; then go_suffix=.exe; fi
compiler="$go_root/bin/go$go_suffix"
tool_dir="$repo_root/tmp/tools/golangci-lint/$lint_version/$go_version/${go_os}_${go_arch}/bin"
lint_exe="$tool_dir/golangci-lint$go_suffix"
export GOTOOLCHAIN=local
export GOBIN="$tool_dir"
export PATH="$go_root/bin:$PATH"

valid_binary() {
    [ -f "$lint_exe" ] || return 1
    metadata=$("$compiler" version -m "$lint_exe") || return 1
    actual_go=$(printf '%s\n' "$metadata" | sed -n '1s/.*: //p')
    actual_module=$(printf '%s\n' "$metadata" | awk '$1 == "mod" && $2 == "github.com/golangci/golangci-lint/v2" { print $3 }')
    actual_os=$(printf '%s\n' "$metadata" | awk '$1 == "build" && $2 ~ /^GOOS=/ { sub(/^GOOS=/, "", $2); print $2 }')
    actual_arch=$(printf '%s\n' "$metadata" | awk '$1 == "build" && $2 ~ /^GOARCH=/ { sub(/^GOARCH=/, "", $2); print $2 }')
    [ "$actual_go" = "$go_version" ] && [ "$actual_module" = "v$lint_version" ] &&
        [ "$actual_os" = "$go_os" ] && [ "$actual_arch" = "$go_arch" ]
}
if ! valid_binary; then
    mkdir -p "$tool_dir"
    "$compiler" install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$lint_version"
    if ! valid_binary; then
        printf '%s\n' 'Installed linter version/compiler verification failed' >&2
        exit 1
    fi
fi
if [ "${1:-}" = --install-only ]; then exit 0; fi
if [ "$#" -eq 0 ]; then set -- run ./...; fi
discover_packages=false
if [ "$1" = run ]; then
    for argument do
        if [ "$argument" = ./... ]; then discover_packages=true; fi
    done
fi
if [ "$discover_packages" = true ]; then
    package_rows="$tool_dir/lint-package-rows-$$.txt"
    package_list="$tool_dir/lint-packages-$$.txt"
    "$compiler" list -e -f '{{.ImportPath}}|{{.Dir}}' ./... > "$package_rows"
    : > "$package_list"
    skipped=0
    retained=0
    while IFS='|' read -r package_import package_dir; do
        [ -n "$package_import" ] || { printf '%s\n' 'Invalid Go package discovery result' >&2; exit 1; }
        if [ -n "$package_dir" ]; then
            if git -C "$package_dir" check-ignore -q -- .; then
                tracked=$(git -C "$package_dir" ls-files --cached -- .)
                if [ -z "$tracked" ]; then skipped=$((skipped + 1)); continue; fi
            else
                ignore_exit=$?
                [ "$ignore_exit" -eq 1 ] || { printf '%s\n' 'Cannot inspect package ignore status' >&2; exit 1; }
            fi
            package_prefix=$(git -C "$package_dir" rev-parse --show-prefix)
            package_import="./${package_prefix%/}"
        fi
        printf '%s\n' "$package_import" >> "$package_list"
        retained=$((retained + 1))
    done < "$package_rows"
    [ "$retained" -gt 0 ] || { printf '%s\n' 'No maintained Go packages discovered' >&2; exit 1; }
    printf 'Linting %s maintained packages; skipped %s ignored, untracked scratch packages.\n' "$retained" "$skipped"
    # The for-loop snapshots the original arguments before rebuilding the list.
    first_argument=true
    for argument do
        if [ "$first_argument" = true ]; then set --; first_argument=false; fi
        if [ "$argument" = ./... ]; then
            while IFS= read -r package_import; do set -- "$@" "$package_import"; done < "$package_list"
        else set -- "$@" "$argument"; fi
    done
fi
exec "$lint_exe" "$@"
