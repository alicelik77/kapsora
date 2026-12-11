# İş Bankası local binding closeout

**Later checkpoint, 2026-10-13:** The representative customer demo now has an ACTIVE program/plan and published demo rights, with a verified invoice-ready claim. See the [current presentation guide](../runbooks/customer-demo.md). The DRAFT state below is the earlier binding checkpoint and is retained as historical evidence.

**Checkpoint:** 2026-10-13. This records a durable local binding in the `DEMO_A` tenant, based on the owner's selected PDF baseline. The program and plan remain drafts without published entitlements. This is local project configuration, not external bank confirmation or production deployment.

## Durable local records

| Record | Local value |
|---|---|
| Tenant | `DEMO_A` — `01a065ec-59b4-7594-8ab6-014111ca4e81` |
| Payer directory entry | Türkiye İş Bankası A.Ş.; VKN `4810058590`; `01a135da-a2cf-74a3-838a-1faf82a51775` |
| Sponsor | `DEMO_SPONSOR` — `01a09098-b146-74f0-928c-d9ebd798e982` |
| Program | `ISBANK_HEALTH`, `İş Bankası sağlık finans pilotu`, type `INSURANCE_ASSISTANCE`; `01a135da-a2f6-7967-a516-1c0937dfcdf7`; DRAFT |
| Plan | `ISBANK_STANDARD`; `01a135da-a30d-752d-bed0-2e313455b47f`; DRAFT, with no published version or entitlements |
| Published policy head | `01a135df-f78f-7ce4-9bbe-36017f3be01d` |

The legal name and tax number were checked against İş Bankası's [official disclosures](https://www.isbank.com.tr/aciklamalar) and [official company document](https://www.isbank.com.tr/bankamizi-taniyin/Documents/yatirimci-iliskileri/B%C3%96L%C3%9CNMEPLANIVEEKLER%C4%B0.pdf). The public sources support the directory identity only; they do not establish that this entity contracts with or pays any particular facility.

## Local persistence and authority

The local `kapsora` database was at schema version 61 before the change and version 70 afterward, with no dirty migration state. A custom pre-migration backup is at `tmp/isbank-binding-before-v61.dump` (4,728,388 bytes; 1,965 archive entries, verified through a 1,976-line `pg_restore --list` result). The project's development process group was restarted, including API, worker, scheduler and three web apps. API port 8090 and UI port 5181 were left running; unrelated applications on ports 8080 and 5173 were unchanged.

Two DEMO_A-only, non-system operator roles were provisioned for the existing `admin.a` and `reviewer.a` accounts. Their permissions are limited to policy read/draft and read/publish respectively; existing roles and passwords were not changed. Provisioning is auditable and rerunnable:

```powershell
go run ./cmd/seed health-finance-policy-operators DEMO_A admin.a reviewer.a
```

One focused independent native PostgreSQL integration test passed in 4.09 seconds, covering exact grants, tenant isolation, actor separation, audit rollback, unintended grantees and duplicate/rerun behavior. Scoped seed lint and vet passed. The API and seed commands build, and repeating SQLC generation produced no drift across the 62 generated artifacts checked. No credentials, session values, or tokens are part of this record.

## Source baseline and published policy

The baseline is the owner's selected 47-page MEDIGAP facility guide, revision 1.9, SHA-256 `259a252fabc218367443e34acc0b92ad8063f4ead573d8615797af49348df1d0`; the [pilot dossier](isbank-health-finance-pilot.md) and [rule catalogue](isbank-rule-catalogue.md) record its source history. Project configuration treats this PDF as the current pilot baseline because the owner selected it. Its revision and HTTP metadata are not an effective date and do not prove current contractual rules.

The initial bank policy started October 13. Because admission selects by admission date and batch counts select by period start, an October 3 admission (D−10 on October 13) and a batch period starting October 1 would have used tenant fallback values. A new complete publication corrected this boundary. Only the four bank intervals now start at `0001-01-01` with no end date, matching the user's instruction that the accepted PDF baseline remains applicable until changed. This is a technical supported-date baseline marker, not a claimed external bank effective date. The old head `01a135da-a47e-79f2-9ab4-c1fb0c7280b8`, immutable content IDs and unrelated intervals were preserved. The configuration date is recorded separately as October 13, 2026.

The bank payer has inpatient backdate 10 days, future 0 days, and regular batch minimum 50 / maximum 100 invoices. The four immutable content records cite PDF p. 9 (`MED-INPAT-001`) or p. 19 (`MED-BATCH-001`), with the accepted hash and basis `PROJECT_BASELINE`. The other payer `DEMO_PAYER` (`01a09098-b14d-7796-b11e-01b5159bc26c`) retains tenant values 3 / 30 admission days and 1 / 500 batch invoices. Authenticated previews for both payers passed for October 1, 2, 3, 13 and 14; rerunning the setup retained IDs and created no extra head. The head has eight entries. Base admission, payer admission context and batch-count activations are active; PDF source references were separately verified on the four bank entries.

The browser/API review used the real API behind port 5181, with no service-worker mock responses. It confirmed the bank payer and draft plan are visible, and the policy page fits a 390px viewport without browser errors. Evidence is in `tmp/isbank-binding-browser/result.json` and its screenshots. The program type has localized labels: “Insurance assistance” and “Sigorta Asistansı.” The resumable authenticated runner and non-secret receipts are `tmp/isbank_bind_local.py` and `tmp/isbank-binding-state.json`. The private test PostgreSQL instance on port 56432 was stopped after verifying zero other clients and zero test databases; the durable application remains running.

## Limits and remaining work

The plan is intentionally DRAFT and has no entitlements, so a bank-program patient stay cannot be completed through an authorized entitlement path. This closeout does not claim end-to-end admission, MEDIGAP integration, complete MEDIGAP parity, production IAM certification, bank acceptance, or live deployment. Monthly exception/group mappings remain inactive and unbound. Real entitlement design, facility/contract relationships, external effective dates, and institutional review remain open. HF-01 remains ACTIVE.
