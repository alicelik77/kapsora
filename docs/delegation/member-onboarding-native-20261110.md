# Member onboarding backend native verification — 2026-11-10

Owner: S1 (`gpt-6-sol`). Disposable PostgreSQL 18 databases were created and dropped by `dbtest` using the local `KAPSORA_TEST_ADMIN_DATABASE_URL` from `.env`. No hosted tenant was mutated by these checks.

## Focused passing commands

The commands below were run from the repository root with that test URL set in the process environment, without printing it.

| Command | Result |
|---|---|
| `sqlc generate` | Pass; invitation query output regenerated. |
| `go test ./db/tests -run '^TestMigrateUpFromEmptyDatabase$' -count=1 -v` | Pass; migration 000076 applies to a fresh schema. |
| `go test ./db/tests -run '^TestMemberInvitationUpgradeFromCurrentSchema$' -count=1 -v` | Pass; migration 000075 → 000076 preserves a pending GENERAL invitation's purpose, channel and status. |
| `go test ./internal/identity/transport/http -run '^TestMemberInvitationReviewedManualNewAccount$' -count=1 -v` | Pass; paired grants, maker/checker separation, preapproval handoff refusal, review list, proof privacy, existing-account refusal, new account/member grant and acceptance replay. |
| `go test ./internal/identity/transport/http -run '^TestGeneralInvitationManualHandoffRotatesWithoutOutbox$' -count=1 -v` | Pass; manual create, no mail outbox, rotation invalidates old proof, no proof in create receipt. |
| `go test ./internal/identity/transport/http -run '^TestMemberInvitationConcurrentTargetAndCancel$' -count=1 -v` | Pass; one concurrent person-target intent succeeds, the other conflicts; stale version denies; cancel clears open intent. |
| `go test ./internal/identity/transport/http -run '^TestMemberInvitationAcceptRollsBackWhenMakerAuthorityRevoked$' -count=1 -v` | Pass; authority recheck refuses proof; actor and PERSON grant counts unchanged. |
| `go test ./internal/identity/transport/http -run '^TestInvitation(NewAccountAtomicRecoveryAndPrivacy\|ExistingAccountConsentPrivacyAndReplay)$' -count=1 -v` | Pass; existing GENERAL invitation behavior retained. |

`go test ./internal/identity/...` passed with the current code. The broad `go test ./db/tests` attempt failed on an unrelated localized error-string assertion in `hf013o_admission_payer_migration_review_test.go:125` (PostgreSQL returned SQLSTATE 42501 with Turkish text), then hit the package's ten-minute timeout during the large suite. Root is changing that assertion to check SQLSTATE. The broad run was not used as onboarding evidence.

Final focused rerun after the immutable-target trigger, command receipt response field, configurable session idle timeout, and exact-recipient detail change: `sqlc generate`; `go test ./db/tests -run '^Test(MemberInvitationUpgradeFromCurrentSchema|MigrateUpFromEmptyDatabase)$' -count=1 -v`; `go test ./internal/identity/transport/http -run '^Test(MemberInvitation|GeneralInvitationManual)' -count=1 -v`. All passed on disposable PostgreSQL 18 databases. Migration 000076 is frozen at this state.

After the focused rerun, the reviewed member test added changed-person-version idempotency refusal, same-key approval replay, and concurrent anonymous acceptance (one account/grant success, one conflict). `go test ./internal/identity/transport/http -run '^TestMemberInvitationReviewedManualNewAccount$' -count=1 -v` passed again.

`go test ./internal/identity/transport/http -run '^TestMemberInvitationRefusesHistoricalPersonAndCorruptRole$' -count=1 -v` passed: an expired historical PERSON grant still blocks onboarding; a tenant MEMBER role missing one canonical permission blocks intent creation, and neither refusal persists an intent.

Final bounded lint cleanup changed only formatting/checked rollback and equivalent boolean/switch syntax in identity files. `gofmt -l` on touched files was empty and `go test ./internal/identity/... -run '^$'` passed compilation. The installed direct `golangci-lint` cannot decode Go 1.27 export data; the repository's pinned `sh scripts/lint.sh` cannot run from this PowerShell host because `sh` is unavailable. Root retains the aggregate lint gate.

`go test ./internal/claim/application -run '^TestMedicalReviewerCannotDecideOwnPersonClaimAndStateIsUnchanged$' -count=1 -v` passed on disposable PostgreSQL: own-person decision returns `ErrOwnFile`, and status, row version, line decision and ledger remain unchanged.

## Remaining integration checks

S2 Sol review identified and S1 repaired command-time session/tenant authority, idempotency version fingerprinting, canonical-role preflight and safe command replay. Root's local browser flow passed maker/checker review, manual handoff, anonymous acceptance, member login, own-person access and forbidden admin access. Hosted activation and browser acceptance belong to root and S3. No production delivery is claimed; manual handoff is explicitly not email delivery.
