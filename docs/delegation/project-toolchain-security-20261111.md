# Go toolchain security gate — 2026-11-11

**Later checkpoint:** patched maintained-scope lint passed with zero issues. `20261111-fiscal-retention-rc1` was rebuilt with Go 1.27.4, verified as static Linux amd64, rebuilt from its source archive, Linux-smoke-tested and uploaded with remote readback. Activation is pending; see [release checkpoint](fiscal-retention-release-20261111.md). The final scan retains ten module-only findings and zero reachable-symbol findings. Earlier open items below describe their historical checkpoint.

Status: **patched local source scan and API build passed; deployable release rebuild and readback remain open**. This supersedes the older zero-reachable-symbol assertion in [I10-04 dependency verification](I10-04-dependency-secret-verification-report.md) for the newer vulnerability database. The earlier scan was valid for its 2026-10-17 database and source snapshot; it is not current evidence for release admission.

## Finding and evidence

Root ran `go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 -json ./internal/... ./cmd/... ./api/generated/...` with Go 1.27.2. The retained JSON is `tmp/full-acceptance-20261110/project-vulnerability-check.log`; its exit receipt is `.exit` and reads **0**. Its config records Go 1.27.2, source/symbol scan and Go vulnerability DB last modified `2026-11-11T02:51:11Z`. Exit 0 for this JSON invocation **does not mean zero findings**.

The JSON contains 66 finding objects across 12 advisory IDs. Two standard-library advisories have source call traces beyond package/module membership:

| Advisory | Local scan | Official correction |
| --- | --- | --- |
| [GO-2026-6809](https://pkg.go.dev/vuln/GO-2026-6809), compromised intermediate trust in `crypto/x509.Certificate.Verify` | Three finding objects, including a call trace; stdlib v1.27.2. | Fixed in Go 1.27.3. |
| [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859), HTTP/1 `MaxBytesReader`/header race in `net/http` | 53 finding objects, including call traces; stdlib v1.27.2. | Fixed in Go 1.27.4. |

The remaining ten IDs have only module-depth findings in this scan: nine `golang.org/x/image` advisories and one unmaintained OpenPGP (`golang.org/x/crypto/openpgp`) advisory. They are **not** counted as reachable-symbol findings here. This is not a claim that all advisory IDs or dependency severities are clear. The [Go release history](https://go.dev/doc/devel/release#go1.27.4) confirms Go 1.27.4 was released 2026-11-10 with `net/http` security fixes; it also records the 1.27.3 `crypto/x509` security fix. The exact fixed versions above are present in the scan's OSV records.

## Minimal maintained-source correction

Go 1.27.4 was preloaded without a system installation or global environment edit using a process-local `GOTOOLCHAIN=go1.27.4`; `go version` and `go env GOVERSION` returned `go1.27.4 windows/amd64`. After root released the native-test source freeze, the correction was:

1. Changed the `go` directive in `go.mod` from `1.27.2` to `1.27.4`. The unrelated pre-existing fpdf/x/image dependency edits in `go.mod` and `go.sum` were preserved; this toolchain change did not edit `go.sum`.
2. Changed the explicit build-machine version in `docs/runbooks/deploy-celikpanel.md` from Go 1.27.2 to 1.27.4. Older historical report text remains historical evidence.

All four maintained GitHub CI `actions/setup-go` steps use `go-version-file: go.mod`; no separate CI version pin was found. `scripts/lint.ps1` and `scripts/lint.sh` resolve the project-selected compiler and cache their pinned linter by compiler version; the first 1.27.4 lint run may install a fresh project-local linter binary. The scripts need no version text change. Existing 1.27.2 binaries and RC1 artifacts remain built with the vulnerable standard library and must **not** be deployed as the corrected release.

## Patched verification and remaining release work

`GOTOOLCHAIN=auto go version` and `go env GOVERSION` selected Go 1.27.4. The exact maintained-scope govulncheck command above was rerun with the patched compiler; receipts are `tmp/full-acceptance-20261110/project-vulnerability-check-go1274.log` and `.exit`. JSON config records Go 1.27.4 and the same 2026-11-11 vulnerability DB timestamp. The raw exit is 0; independently parsing every JSON object found **10 finding objects, all trace depth 1**, across the nine x/image and one OpenPGP IDs. GO-2026-6809 and GO-2026-6859 no longer appear among findings, and there are **zero reachable-symbol findings** in this scan. The 10 module-only findings are retained, not called clean.

`go build -o tmp/full-acceptance-20261110/api-go1274-security-check.exe ./cmd/api` returned build exit 0. `go version -m` readback on this **local Windows test binary** reports `go1.27.4`; it is not the Linux deployment artifact. The patched compiler's project lint gate and a Linux release package/readback were not run in this checkpoint. Root must rebuild and read back the actual release artifact before deployment; only that patched artifact can become a deployment candidate. Native test results and any hosted activation remain separately recorded. This document claims the local security correction and verification above, not deployment or institutional acceptance.
