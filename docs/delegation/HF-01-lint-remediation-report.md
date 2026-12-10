# HF-01 Go lint remediation report

Date: 2026-10-13. Status: the maintained-package Go lint gate passes with zero issues across 129 packages. The focused guard tests and cleanup checks also pass. Earlier toolchain-blocked records remain historical; the literal `./...` failure on ignored scratch files is preserved below.

## Finding and implementation

The original `golangci-lint` blocker was an analyzer/compiler export-data mismatch: the installed analyzer accepted Go export format v4 while the rebuilt compiler emits v5. The upstream `golang.org/x/tools` v0.50.0 release and its v5 export support were verified, and the workspace toolchain was rebuilt as Go 1.27.2.

The remediation pins golangci-lint 2.14.0 in `.golangci-version`. Shared lint helpers validate the workspace compiler/version and verify cached binary metadata including Go version, GOOS and GOARCH. Cache keys include workspace version, compiler, OS and architecture. An independent review found missing GOOS/GOARCH metadata checks in both helpers; Root added those checks, then reran the PowerShell and Git Bash version checks successfully. `Makefile` and `dev.ps1` delegate to the shared lint entry point. GitHub Actions v8 reads the version file through step output and installs via `go install`; v8 does not support the action's `version-file` input.

The default helper now discovers maintained packages and excludes only directories Git positively marks ignored that contain no tracked files. It retains newly added nonignored source, tracked source, and packages with loading errors; explicit scopes remain unchanged. The implementation uses Git's prefix-relative path form to correctly handle ignored directory metadata.

## Verification

- Maintained-package lint: PASS, exit 0, 0 issues across 129 packages. Two Git-ignored untracked scratch directories were excluded by the package selector.
- Exact command: `powershell -NoProfile -ExecutionPolicy Bypass -File scripts/lint.ps1 run --max-issues-per-linter 0 --max-same-issues 0 --output.json.path tmp/hf-lint-v214-maintained.json --output.text.path tmp/hf-lint-v214-maintained.txt ./...`.
- Literal `golangci-lint run ./...`: failed on old Git-ignored scratch programs under `tmp` (duplicate declarations and G304). Those files are outside maintained source. No lint configuration was weakened and no scratch files were changed.
- The first maintained-package selector attempt had an import-path `stat` error; package discovery was corrected to use Git's prefix-relative paths, then the exact wrapper command above passed.
- Earlier capped HF-scoped lint output showed 27 findings; that was a capped display, not the total finding count. Sol fixed the reported core findings; uncapped HF-scoped lint then passed with zero findings.
- PowerShell installation/version/configuration checks, Git Bash syntax and cached/fresh fixture installation, and exit-code-3 forwarding test: PASS. The exit-code test was independently reviewed.
- Focused native PostgreSQL guard tests for int32 bounds: PASS, 104.6s and 53.2s.
- Semantic review of helper changes: PASS; no semantic regression found.
- Cleanup: the verified owned disposable PostgreSQL data directory was stopped; zero test connections and test databases remained. Ports 56432 and 5208 have no listeners.

The Oct 12 affected-package test command remains a separate recorded outcome: its aggregate exited 1 solely on 26 missing Turkish HTTP problem messages. All other package results passed; after the catalog correction, targeted `go test ./internal/platform/httpx -count=1` passed. That aggregate was not rerun. See the [3k report](HF-01.3k-report.md) and [frontend/backend evidence note](../../tmp/hf-final-frontend-evidence.txt).

HF-01 remains ACTIVE and ADR-024 remains Proposed. Named-tenant activation, live institutional values, operator database changes, deployment, owner/calendar sign-off and institutional acceptance remain external gates.
