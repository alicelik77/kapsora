# I10-04 customer-demo API readiness report

Date: 2026-10-16. Planning: Astra (`gpt-6-astra`). API-only checkpoint and acceptance: root. Status: **PASS for the bounded read-only API checkpoint**.

Five existing roles were checked against schema 73: `admin.a`, `member.a`, `provider.a`, `billing.a`, and `financial.reviewer`. The final receipt records 42 requests: 27 business reads (19 semantic assertions, seven HTTP-only checks, and one expected member-person 404), ten login/tenant-switch requests, and five logout responses (204). All required routes passed for the intended roles. The check used only authentication/session operations and reads; it sent no business mutations.

A before/after fingerprint of 32 selected business tables matched. The harness source had zero drift. The final pass was verified at 2026-10-16T19:36:48.9746008Z (`../../tmp/i10-04-demo-readiness/completion-status.json`, `receipt.json`). The initial harness attempt compared generic entitlement code `LODGING_NIGHT` to the existing demo profile `ISBANK_DEMO_INPATIENT_DAY`; the harness assertion was corrected without changing application code or business data, then the checkpoint passed.

This is an API-only read check, not a browser walkthrough or visual review. It does not claim live scanner or external bank/fiscal/ERP integration acceptance, deployment, institutional acceptance, full repository CI, or completion of the broader security work package. Preserve the guide's existing business content and historical browser dates.
