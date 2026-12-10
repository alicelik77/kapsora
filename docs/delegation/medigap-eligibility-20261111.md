# MED-ELIG-002 implementation evidence — 2026-11-11

The published health finance policy registry now accepts `eligibility.historical_lookback_days` as an integer from 0 to 3650 at tenant or payer scope. Migration 000077 expands the database key, value-kind, range, and payer-scope constraints. The eligibility check derives the payer from the selected enrollment and program in its tenant transaction. It resolves the effective policy on the requested civil service date and compares that date with the tenant-local command day using calendar-day arithmetic. D-N is inclusive; D-(N+1) is ineligible. A future service date remains subject to existing eligibility behavior. An absent configured record leaves the legacy check unchanged, while a configured zero-day record is active.

The rejected result is stored as an immutable eligibility evaluation with `HISTORICAL_WINDOW_EXCEEDED`, policy revision/content provenance, and an access audit reason. The check returns before lazy entitlement account creation. Accepted configured decisions also carry provenance in the result snapshot. Runtime wiring is in `internal/app/api/main.go` and `internal/app/scheduler/scheduler.go`; the policy resolver is `internal/healthfinancepolicy/infrastructure/postgres/eligibility_runtime.go`. The service and result changes are in `internal/benefit/eligibility/`. The admin registry display has English and Turkish labels and descriptions.

No separate activation capability was introduced or claimed. Publishing a schedule with a configured eligibility record activates this new consumer for its applicable scope and service dates. There was no deployment or production database write.

## Verification

- `go test ./internal/benefit/eligibility ./internal/healthfinancepolicy/domain ./internal/healthfinancepolicy/infrastructure/postgres ./internal/app/api ./internal/app/scheduler` — passed.
- Native PostgreSQL 18: `go test -count=1 -run TestHistoricalRejectionStoredBeforeAccountsOpen -v ./internal/benefit/eligibility` — passed; the stored evaluation retains provenance and no entitlement account opens.
- Native PostgreSQL 18: `go test -count=1 -run TestPublishedHistoricalEligibilityPolicy -v ./internal/healthfinancepolicy/infrastructure/postgres` — passed after applying migrations through 000079; proves published tenant zero and payer ten resolution.
- Native PostgreSQL 18: `go test -count=1 ./internal/benefit/eligibility ./internal/healthfinancepolicy/domain ./internal/healthfinancepolicy/infrastructure/postgres` — eligibility and domain passed. The postgres package found two preexisting tests asserting exactly nine registry keys. Those expectations were updated; rerun of both failed tests plus the published-policy test passed.
- `git diff --check` on owned files and JSON parsing of both i18n locale files — passed.

Native tests used the isolated local `KAPSORA_TEST_ADMIN_DATABASE_URL=postgres://postgres@127.0.0.1:56432/postgres?sslmode=disable` test server. The 000077 down migration was not exercised.
