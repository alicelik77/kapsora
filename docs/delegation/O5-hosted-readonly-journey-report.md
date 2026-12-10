# O5 hosted read-only journeys — 10 November 2026

## Historical RC2 journey: four roles, 40 views

The controlled hosted run passed four roles and 40 desktop/mobile views. The financial reviewer reached claim detail but the current hosted bundle requested `GET /api/v1/service-definitions/:id` and received 403. The suite correctly failed its zero-GET-failures assertion. This is a real UI permission mismatch, not a reason to grant `catalog.read` to the reviewer.

The local backoffice fix gates the optional claim service-name lookup on `catalog.read`, keys its cached name by actor, and retains the claim's own service code as the restricted-role display. A mock regression checks no lookup without permission, a successful lookup after permission is granted, and no cached-name display after permission is removed. The focused file passed 4/4 tests; backoffice TypeScript and scoped ESLint passed. The hosted financial journey remains **unverified on the corrected bundle** until that bundle is released and the root-controlled read-only rerun completes.

The hosted harness now records console source path and location plus failed response method, path and status, with query strings, messages and payloads omitted. A separate unauthenticated GET-only browser probe identified the common login console error as pre-auth `GET /api/v1/session` 401. The harness retains that response and one matching console event as expected. One pre-auth login 429 and its console event are expected only after the existing bounded retry succeeds with 200. Every other failed response, console error and page error fails the journey, including a pre-auth session 500 or financial catalog 403. Existing per-page GET assertions also remain. Classifier regression tests passed 5/5, alongside 4/4 lookup-permission tests. No hosted business write was sent by this diagnostic work.

This evidence does not establish hosted writes, upload/scanning, recovery, formal UAT, or deployment of the local correction.

## RC3 actual hosted read-only acceptance — 10 November, 04:13 UTC

After activation, a new run against the actual hosted site passed five roles and 54 desktop/mobile views: administrator (10), member (8), clinical provider (8), provider billing (14), and financial reviewer (14). The active-version check at 04:08:04 UTC recorded health/readiness `ok`/`ready` and all three app asset hashes matching `20261110-review-desk-rc3`. The journey recorded **zero blocked business writes, zero unexpected browser errors, and zero failed observed GETs**. The prior financial service-name 403 did not recur on RC3.

This actual-site read-only run supersedes the earlier RC2 result for those observed routes. It does not mean the separately designed credentialed candidate-frontend preview was run; that preview remains **NOT RUN** because its redirect guard did not establish a strict pre-send boundary. It also does not cover hosted decisions, upload/scanning, payment, recovery, or institutional UAT. C1 reconciliation-history and C2 report-diagnostic changes are later local source work and are not included in RC3.

## Separate candidate frontend preview disposition — NOT RUN

The separate candidate frontend preview was **not run with credentials**. Its local helper passes focused route, manifest-hash, traversal, origin and tamper tests, but Playwright's `route.continue()` follows a backend redirect without invoking the route guard again. Reactive context-close checks do not prove that an external redirected request is stopped before transmission. Thus no local-candidate-to-active-API preview receipt exists. The direct actual-site RC3 read-only acceptance above is a different test and passed its bounded route scope. See [the bounded preview evidence](O5-candidate-frontend-preview-not-run.md).
