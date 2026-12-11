# Role, identity, and configuration local acceptance — 2026-11-10

Initial environment: Windows local PostgreSQL through `KAPSORA_TEST_ADMIN_DATABASE_URL`; each `dbtest.New` case created and dropped a separate fresh database. Later sections record separate local browser and hosted RC2 journeys.

## Independent role boundary

`go test ./internal/identity/application -run TestAllSystemRolesResolveIndependentPositiveAndNegativeAuthority -count=1 -v` **PASS**. The new test `internal/identity/application/role_acceptance_test.go` provisions 17 distinct actors and one normal grant each. Every row checks one granted and one refused permission through `identity.Require`, rejects permission leakage to both other apps and to another tenant, and verifies its scope. Provider roles prove permission and organization scope remain joined; the member proves PERSON binding. This test checks authorization resolution, not a complete business workflow for each role.

| Role | Granted capability checked | Refused capability checked |
|---|---|---|
| TENANT_ADMIN | identity.user.manage | health.clinical.read |
| PROGRAM_MANAGER | plan.manage | plan.publish |
| PLAN_PUBLISHER | plan.publish | plan.manage |
| CONTRACT_MANAGER | contract.manage | contract.publish |
| CONTRACT_PUBLISHER | contract.publish | contract.manage |
| RULE_AUTHOR | rule.draft | rule.publish |
| RULE_APPROVER | rule.publish | rule.draft |
| MEDICAL_REVIEWER | claim.medical.review | settlement.approve |
| FINANCIAL_REVIEWER | claim.financial.review | health.clinical.read |
| PAYER_APPROVER | settlement.approve | report.export.sensitive |
| AUDITOR | security.audit.read | program.manage |
| PROVIDER_ADMIN | provider.practitioner.manage | health.clinical.read |
| PROVIDER_STAFF | health.case.manage | claim.financial.review |
| PROVIDER_BILLING | batch.submit | health.clinical.read |
| PROVIDER_RESERVATION | accommodation.booking.manage | health.case.read |
| SPONSOR_HR | invoice.read | health.clinical.read |
| MEMBER | accommodation.booking.create | member.manage |

## Focused native workflow campaigns

All commands loaded `.env` through `Import-DotEnv` without printing values. Tests ran serially with `GOFLAGS=-p=1` and `-parallel=1`.

1. `go test ./internal/identity/application ./internal/identity/transport/http ./internal/benefit/application ./internal/benefit/transport/http ./internal/contract/application ./internal/contract/transport/http ./internal/rules/application ./internal/rules/transport/http ./internal/provider/application -run 'Test(AllSystemRoles|DirectoryRole|DirectorySuspend|Invitation|PersonScope|ProviderCatalog|MakerChecker|AdjustmentMakerChecker|PlanVersionLifecycle|PublishRejectsTheSubmitter|PublishNeedsASecond|PublishNeedsADifferent|SubmitRefuses|PublishedVersionRefuses|ProviderScopedActor|PermissionDenialsAreAudited)' -count=1 -parallel=1` — **PASS** in every package. The rules HTTP package had no selected test in this command and is covered by the next command.
2. `go test ./internal/rules/transport/http ./internal/contract/transport/http ./internal/benefit/transport/http ./internal/provider/application ./internal/notification/application -run 'Test(PublishGateOverHTTP|ReadOnlyCallerCannotSeeOrWriteADraft|ConcurrencyPreconditions|PublishNeedsASecondPersonAndFreezesTheSheet|MakerCheckerPublishThroughHTTP|ProviderProfileIsUniquePerOrganizationAndNeedsTheProviderRole|PractitionerRegistrationRoundTripAndPlaintextNeverEscapes|NotificationTravelsFromAnOutboxEventToASentMessage)' -count=1 -parallel=1` — **PASS** in every package.
3. Started only the local Mailpit sink, then `go test ./internal/notification/application -run '^TestANotificationActuallyArrivesInMailpit$' -count=1 -v -parallel=1` — **PASS**; stopped the Mailpit process afterward. This proves local captured SMTP, not external delivery.

The selected HTTP tests include actual routes for invitation create/accept/cancel, grant/revoke/suspend with ETags and replay, privileged role-change maker/checker, plan and contract publication, rule publication and draft privacy. Provider application tests check provider scope and practitioner lifecycle. No product defect surfaced in this campaign.

## Limits and policy review

The role template grants `FINANCIAL_REVIEWER` `report.export.sensitive` for claim line descriptions while the acceptance plan says clinical details must be inaccessible; an endpoint-level export content check is still needed to establish whether these statements conflict in practice.

## Additional fresh-fixture inpatient campaign

After the identity/configuration run, a separate serialized PostgreSQL campaign completed for A10. The command selected actual application and HTTP tests for admission, concurrent and repeated admission refusal, approval and rejection, extension, discharge, segment overlap, fund release, source-backed claim allocation and return, provider scope, financial/clinical projection, and HR clinical exclusion:

`go test ./internal/health/application ./internal/health/transport/http ./internal/claim/application ./internal/claim/transport/http -run 'Test(SecondOpenStay|TwentyConcurrentCreates|AnotherProviderMayAdmit|AdmissionWindow|ApprovingTheRequest|RejectingTheRequest|PartialApproval|RedeliveredDecision|SecondExtension|ExtensionOf|RejectedExtension|Discharge|CancelReleases|OverlappingSegments|CompanionMayOverlap|ExclusionConstraint|PendingExtensionIndex|StayAdmission|StayRuntime|AdmissionDecision|LateExtensionDecision|FailedAdmissionTransition|FailedExtensionTransition|ConcurrentAdmission|StayFinancialProjection|StayClinicalProjection|StayListIsBounded|StayCommands|StayReconciliation|PutStaySegments|SponsorHRCannotSeeAReportsClinicalHalf|Inpatient|DedicatedInpatient|MixedInpatient|OtherProviderExtension|GenericClaimCannotBypassInpatient)' -count=1 -parallel=1`

**PASS:** `internal/health/application` (151.698s), `internal/health/transport/http` (26.969s), `internal/claim/application` (53.604s), `internal/claim/transport/http` (0.193s). These are local fresh-database workflow tests. They do not establish a hosted inpatient journey or hosted document scan.

## Separate account browser and HTTP acceptance

After remote database access became available, a new synthetic person was created through hosted `POST /api/v1/people` using the normal API; its credential-free ID is in `tmp/hosted-role-acceptance/person.json`. A one-time offline fixture provisioner (`tmp/hosted-role-acceptance/provision/main.go`) with explicit database host/name/user/TLS and cohort guards used normal identity `CreateAccount` and `GrantRole` for 17 **new**, distinct hosted actors. It did not alter existing accounts, memberships, grants, organizations, or policies. The credential-free manifest is `tmp/hosted-role-acceptance/manifest.json`; passwords/database URL came from private runtime files and were never emitted. Local fixture accounts are independently recorded in `tmp/local-role-acceptance/manifest.json`.

On active hosted RC2, the serialized Playwright command `pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/hosted-role-acceptance.spec.ts --project=chromium --workers=1 --reporter=line` with `E2E_HOSTED_ROLE_ACCEPTANCE=1` and private hosted runtime environment **passed 18/18 in 1.5 minutes**. The analogous local command on dedicated UI `127.0.0.1:5181` with `E2E_LOCAL_ROLE_ACCEPTANCE=1` **passed 18/18 in 1.3 minutes**. The first local run had provider/member 403s before tenant activation; waiting for the session's active tenant fixed those test timing failures. An earlier hosted run was stopped after its first test encountered an incorrectly encoded Turkish login locator; the corrected full run passed. Playwright trace/video/screenshots were off for credential safety. ESLint and Prettier checks of both specs and the hosted person setup spec passed.

Every one of the 17 tests verified a separate browser login and landing, active tenant, `/me` actor ID, sole app, role permissions and person binding, an actual allowed GET returning 200, and an actual refused GET returning 403. The fixture test verified 17 unique account IDs and the exact canonical role set. The HTTP paths were:

| Role | Allowed 200 GET | Refused 403 GET |
|---|---|---|
| TENANT_ADMIN | `/api/v1/admin/users/` | `/api/v1/health-cases/` |
| PROGRAM_MANAGER | `/api/v1/people/` | `/api/v1/contracts/` |
| PLAN_PUBLISHER | `/api/v1/programs/` | `/api/v1/service-definitions/` |
| CONTRACT_MANAGER | `/api/v1/contracts/` | `/api/v1/rule-sets/` |
| CONTRACT_PUBLISHER | `/api/v1/contracts/` | `/api/v1/providers/` |
| RULE_AUTHOR | `/api/v1/rule-sets/` | `/api/v1/contracts/` |
| RULE_APPROVER | `/api/v1/rule-sets/` | `/api/v1/programs/` |
| MEDICAL_REVIEWER | `/api/v1/health-cases/` | `/api/v1/settlements/` |
| FINANCIAL_REVIEWER | `/api/v1/claims/` | `/api/v1/health-cases/` |
| PAYER_APPROVER | `/api/v1/settlements/` | `/api/v1/health-cases/` |
| AUDITOR | `/api/v1/exports/` | `/api/v1/people/` |
| PROVIDER_ADMIN | `/api/v1/providers/` | `/api/v1/health-cases/` |
| PROVIDER_STAFF | `/api/v1/service-definitions/` | `/api/v1/invoices/` |
| PROVIDER_BILLING | `/api/v1/claims/` | `/api/v1/health-cases/` |
| PROVIDER_RESERVATION | `/api/v1/accommodation/properties/` | `/api/v1/health-cases/` |
| SPONSOR_HR | `/api/v1/people/` | `/api/v1/documents/` |
| MEMBER | `/api/v1/me/person` | `/api/v1/people/` |

This proves account-level login, role/context resolution, and one real read boundary in each direction for each role. It does not claim 17 complete state-changing business workflows. Other lanes covered hosted health/lodging and an owned local PROGRAM_MANAGER/PLAN_PUBLISHER maker/checker UI workflow. Hosted invitation mail delivery is still outside this account fixture evidence.

The provider statement download follow-up was rerun after the final button/watermark refinement: `pnpm --filter @kapsora/provider exec vitest run src/billing/StatementDownload.test.tsx --maxWorkers=2` **passed 5/5** (JSDOM emits pre-existing `window.scrollTo` console noise).
