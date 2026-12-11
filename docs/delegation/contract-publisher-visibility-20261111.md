# Contract publisher review visibility — 2026-11-11

## Hosted finding

The owned inpatient RC6 run created a unique program, NIGHT service, 20-unit plan, contract version, and exact-service 750 TRY price item. The maker submitted the contract version. The distinct `CONTRACT_PUBLISHER` then received 404 on `GET /api/v1/contract-versions/{id}` while it was `UNDER_REVIEW`, so the run stopped before tariff publication, admission, or ledger use. Evidence: `tmp/full-acceptance-20261110/hosted-owned-inpatient-rc6.log` and preserved `tmp/hosted-owned-inpatient/receipt-rc6-failed.json`.

## Correction

`contract.publish` now permits reading an `UNDER_REVIEW` version and its price items, package definitions, quotas, payment term, and lodging terms. Draft versions remain visible only to `contract.manage`; ordinary `contract.read` still sees published or retired versions. The parent-status gate is applied inside each tenant-scoped child read. A hidden price list returns the same `PRICE_LIST_NOT_FOUND` response as an unknown list. Publisher write permissions are unchanged. The backoffice review table falls back to service/category/package codes already in the price-item response when the publisher lacks catalog read permission.

The inpatient harness resumes the exact owned RC6 object IDs and requires the publisher to read the submitted version and inspect the exact 750 price item before publishing. The controlled selector 412 remains labeled as UI-only evidence. No second program is created on resume.

The mock contract API applies the same review visibility rule, allowing the backoffice test to run with catalog and contract management permissions removed from the checker. Its review table renders the service code and price before the publish action.

## Local verification

- `tmp/completion-20261110/contract-publisher-visibility-native-db-rc8.log`: application and HTTP contract packages PASS with `KAPSORA_TEST_ADMIN_DATABASE_URL` loaded; database cases executed. The HTTP case checks draft denial, publisher review of all child reads, exact price inspection, edit denial, publish, and ordinary reads after publication.
- `tmp/completion-20261110/contract-publisher-visibility-ui-rc8-final3.log`: backoffice contract tests, 6 PASS; the checker without catalog read sees the service code and amount before publishing.
- `tmp/completion-20261110/contract-publisher-visibility-tsc.log`: backoffice TypeScript PASS (empty log, exit 0).
- Playwright inpatient spec discovery, Prettier, and `git diff --check` PASS in the agent session. Independent Sol review found no blocking issue.

The earlier fast Go logs skipped database cases because the native environment was not loaded. The first database run, `contract-publisher-visibility-native-db-full.log`, failed three test expectations that used the old draft-read policy or a noncanonical decimal string. The RC8 database run above passed after those assertions were corrected; both logs are retained.

RC7 was superseded before upload when the database backed run exposed stale test assertions and the checker UI test exposed mock API divergence. RC8 includes the corrected source and tests. Its hosted runtime verification is pending activation. After activation, run the inpatient harness with `E2E_HOSTED_OWNED_INPATIENT=1` and `E2E_HOSTED_OWNED_INPATIENT_RESUME=1`, then the read-only owned supplement reconciliation. Retain the RC6 failed receipt and all published owned fixtures as evidence.
