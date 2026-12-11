# I10-04: dependency fixes and secret verification

**COMPLETE LOCALLY — 2026-10-17 (Europe/Istanbul), closed 2026-10-16T21:54:55.965381+00:00.** A refreshed scan found six HIGH advisory/package-version matches affecting three development-tooling libraries. Four narrowly targeted dependency resolutions now fix the four underlying HIGH advisories and an adjacent MODERATE advisory. The new CI guard includes development dependencies and unfixed HIGH/CRITICAL findings. Final scans report zero HIGH/CRITICAL vulnerabilities across the analyzed Go and pnpm dependencies. Secret findings were reviewed individually; their nonzero raw scanner exits are retained.

Planning: Astra (`gpt-6-astra`), [plan](I10-04-dependency-secret-verification-plan.md). Sol (`gpt-6-sol`) implemented the dependency updates; separate Sol reviews examined the patch/CI behavior and secret findings. Root ran and reconciled scanners, installation and web verification. Broader WP-I10-04 remains ACTIVE.

## Findings and fixes

| Dependency | Previous resolution | Accepted resolution | Evidence |
| --- | --- | --- | --- |
| `brace-expansion`, minimatch 5 branch | 2.1.4 | 2.1.7 | [CVE-2026-102276](https://github.com/advisories/GHSA-6j4f-fj2g-mc7p), [CVE-2026-102278](https://github.com/advisories/GHSA-qhr7-859c-m2p7), and adjacent MODERATE [CVE-2026-102277](https://github.com/advisories/GHSA-q2hr-2g5m-vwhr) |
| `brace-expansion`, minimatch 10 branch | 5.0.9 | 5.0.12 | Same three advisories; separate compatible major retained |
| `js-yaml`, Redocly branch | 4.3.1 | 4.3.2 | [CVE-2026-84375](https://github.com/advisories/GHSA-2883-xcg3-v3hh) |
| `source-map-js` | 1.2.1 | 1.2.2 | [CVE-2026-93749](https://github.com/advisories/GHSA-68fv-2mgg-jv7q) |

The affected chains run through OpenAPI/Redocly, ESLint/typescript-eslint, and CSS/source-map tooling including Tailwind/PostCSS/Vite. These are dependency findings, not demonstrated exploitation of the running KAPSORA API. `pnpm-workspace.yaml` adds compatible-branch overrides; `pnpm-lock.yaml` changes only the four affected resolutions, their integrity values and dependency references. `package.json`, Go modules and production application source are unchanged. Frozen installation verified the lockfile and the installed dependency graph contains only the accepted versions of these three libraries. No broad upgrade or advisory suppression was introduced.

The existing CI Trivy step stays unchanged. A separate vulnerability-only step pins Trivy v0.76.0 with action v0.36.0, `TRIVY_INCLUDE_DEV_DEPS=true`, `TRIVY_IGNORE_UNFIXED=false`, HIGH/CRITICAL severity and failure exit 1. The action's default-valued input mapping makes the explicit false environment setting useful. Its locally executed equivalent uses the environment settings, not a development-dependency CLI override, and sees 503 pnpm package records instead of the original scope's 162. The initial failing supplemental scan is retained as real negative evidence. [Action definition](https://raw.githubusercontent.com/aquasecurity/trivy-action/v0.36.0/action.yaml), [Trivy flag definition](https://raw.githubusercontent.com/aquasecurity/trivy/v0.76.0/pkg/flag/package_flags.go).

## Scanner outcomes

| Scope | Raw outcome | Interpretation |
| --- | --- | --- |
| govulncheck v1.9.0, Go 1.27.2 | Exit 0 | Zero vulnerable-symbol findings; one module-only GO-2026-5932 finding |
| Trivy v0.76.0, CI-comparable HIGH/CRITICAL, ignore-unfixed, vuln+secret | Initial and final exit 0 | 30 Go / 162 pnpm package records; zero findings in this scope |
| Trivy v0.76.0, development dependencies included, unfixed retained, HIGH/CRITICAL, vuln only | Initial exit 1; final exit 0 | 30 Go / 503 pnpm package records; initial six HIGH matches removed by the patch |
| Gitleaks v8.24.3, repository-configured maintained source | Exit 1, 18 findings | All are included in the reviewed supplemental set; not a raw clean scan |
| Gitleaks v8.24.3, maintained source without repository suppressions | Exit 1, 26 findings | Default upstream rules retained, repository path/regex/fingerprint/inline suppressions disabled; no credible live authentication credential after contextual review |
| Gitleaks v8.24.3, configured local history `--all` | Exit 1, two findings | 297 available local commits; scanner reports 296 commits scanned; both findings are synthetic voucher test fixtures |

All 26 current and two historical findings have individual safe dispositions. They concern test idempotency keys/headers, invitation test requests, an invalid voucher/check-in test, a historical notification-template fixture and one planning-document line. The configured current set is a subset of the supplemental set; 18 + 26 are not 44 independent findings. Final current fingerprints match the reviewed initial fingerprints and the finding-bearing source files did not change. Gitleaks used full redaction. No allowlist, history rewrite or credential rotation was made.

The [Go advisory](https://vuln.go.dev/ID/GO-2026-5932.json) concerns unmaintained `golang.org/x/crypto/openpgp`. The module is present for other functionality, while `go list -deps -test ./...` from the maintained snapshot lists 687 packages and zero affected OpenPGP packages. This is an evidenced non-applicable-package disposition, not a waived reachable vulnerability. The Go code/module graph did not change, so the initial Go result is composed with final dependency/secret rescans rather than unnecessarily repeated.

Database freshness is explicit: govulncheck reports **2026-10-08T22:31:09Z**, also returned by the live [Go DB index](https://vuln.go.dev/index/db.json). Trivy's database was updated **2026-10-16T01:13:54.947Z**, downloaded **2026-10-16T21:32:12.244Z**, with next update **2026-10-17T01:13:54.947Z**. Scans reuse that deliberately refreshed database within its update window. A fresh scan date does not mean every advisory database was published that day.

## Verification and preservation

- Three frozen maintained-source snapshots each contain **2,210 files**: tracked plus non-ignored untracked source, with deleted files omitted and unexpected environment files/reparse points rejected. Initial snapshot: `source-20261016-213211`; dependency-patch checkpoint: `source-20261016-213611`; accepted snapshot after the test correction: `source-20261016-215317`. Ignored `.env`, tools, caches, runtime data and test databases are excluded.
- Only `.github/workflows/ci.yml`, `pnpm-workspace.yaml`, `pnpm-lock.yaml` and `web/apps/backoffice/src/m6.test.tsx` differ between initial and accepted snapshots. Final source and copied-source hashes/inventory match; local Git refs did not change. Report/status documentation is added after scanner closeout and is identified separately from the frozen scanned inventory.
- `pnpm install --frozen-lockfile --ignore-scripts` passed. Installed-version inspection confirms the four accepted resolutions. Installation hooks were intentionally not executed.
- Workspace TypeScript and ESLint checks passed. Composed Vitest acceptance: **1136 passed / 1136 total, 0 pending, 147 files**, zero remaining failures. The initial full run passed 1,134 and failed two tests in M6; its other 146 files remain unchanged. The corrected M6 file passed all nine tests on frozen final source, followed by successful Backoffice typecheck and scoped ESLint/Prettier. This is a full initial run plus a focused correction, not one final-source all-green run. All workspace builds, including Backoffice/Provider/Member, passed; existing chunk-size warnings remain. These are automated unit/component checks and builds, not manual/browser acceptance.
- OpenAPI TypeScript generation with the updated Redocly/YAML/glob chain wrote only an ignored temporary output and exactly matched the maintained generated file: SHA-256 `95453314C3A17A1CC3AE2E375FA219BC9D49B63D5DC21B7EEEC4B58CB2ACD301`.
- Actionlint v1.7.7 passed for the edited workflow; external shellcheck/pyflakes integrations were disabled. Independent Sol review found no blocking issue. This validates workflow syntax and local scanner equivalence, not execution by hosted GitHub Actions.
- The extra Prettier check passed for the lockfile and reported existing double-quote style in workspace YAML. The same warning was reproduced on the initial workspace file with ignore filtering disabled. New entries preserve that existing style; no formatting-only churn or formatter suppression was added. The repository CI formatter targets web/tests rather than this YAML file.
- Native dependencies and API/Admin/Provider/Member remained healthy, with unchanged listener PIDs. No database test instance, migration, seed, runtime restart, deployment, commit, push or external messaging occurred. Existing dev-server processes were preserved; build/test processes loaded the updated installed dependencies.

The two M6 failures were a stale fixture: lodging-term tests chose versions whose parent mock contract was HEALTH, while the existing page only displays lodging terms for ACCOMMODATION contracts. The test-only helper now requires the parent and sets that domain before mount; assertions are unchanged and `api.reset()` isolates each test. Independent Sol review confirmed the correction. The intermediate diagnostic rerun is retained but not used for acceptance because its start overlapped a brief fixture edit/revert; the final nine-test run uses the frozen corrected file. No production domain gate was relaxed and no timeout was increased.

Tool provenance was also checked: the reused Trivy executable matches the executable inside the previously checksum-verified official v0.76.0 archive; the archive itself still matches that recorded SHA-256. Gitleaks' Go build metadata identifies v8.24.3 despite its generic version-command string. See `tool-provenance.json` and `gitleaks-build.txt`.

## Evidence and limits

Local ignored evidence is under `tmp/i10-04-dependency-secret-verification/`: initial/final source manifests and scanner JSON/receipts, sanitized summaries, per-finding dispositions, independent reviews, scanner/database metadata, installed graph, install/web/generation/actionlint receipts, runtime snapshots and `completion-status.json`. Initial findings and raw exit codes remain under `initial/`; redacted Gitleaks history is reused because refs/configuration are unchanged. A PowerShell native-stderr handling issue during the first database download and a relative-directory wrapper issue before the final Trivy launch were corrected; successful download and final scan receipts are present, and neither was represented as a passing scan.

HIGH/CRITICAL scans do not establish that all lower-severity dependencies are clean. The adjacent MODERATE brace advisory was fixed by verified patched versions, not by claiming an all-severity scan. The supplemental secret check still uses upstream default rules and excludes ignored local runtime files by snapshot boundary; local history retains repository suppressions. No external account or credential validity probing was performed. Full hosted CI, external integration, penetration testing, manual screens, production deployment and institutional acceptance remain unclaimed.

The next recommended automatic checkpoint is bounded session validity and CSRF verification: expired/revoked/suspended sessions and missing/invalid CSRF must be refused before protected effects. Step-up, lockout/rate limits and broader authentication review stay separate. Manual screens remain deferred by the user. No next package is started by this report.
