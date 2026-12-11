# O12 exact money display — bounded frontend result

Date: 2026-11-10. Status: **focused display checks and independent review passed; broader frontend final suite remains in progress.** This covers presentation of existing monetary values only. It does not change amounts, rounding policy in business logic, or financial decisions.

## Behavior reviewed

[`formatMoney`](../../web/packages/i18n/src/format.ts) formats decimal-string API amounts without converting the amount through binary floating point. For numeric(20,6) values it rounds the display to two minor-unit digits, with halfway values rounded away from zero; it preserves the sign of values rounded to negative zero and handles carry across the integer boundary. Locale grouping, decimal separators, digits and sign literals come from `Intl.NumberFormat`; the ISO currency code remains explicit after the amount.

Examples covered include `90071992547409.91` → `90.071.992.547.409,91 TRY` in Turkish formatting, and `99999999999999.999999` → `100.000.000.000.000,00 TRY`. Malformed or out-of-bound decimal text produces an empty display. When callers provide a JavaScript `number`, formatting can only display the value already represented by that number; it cannot recover decimal precision lost before the formatter receives it. Decimal-string API values are the exact path.

## Evidence

- The author reports 11 i18n formatter tests passed in [`format.test.ts`](../../web/packages/i18n/src/format.test.ts), including large positive/negative decimal strings, halfway rounding, negative zero, carry, locale grouping/digits, malformed input and non-finite numeric inputs.
- The actual exported `formatMoney` module passed the Chromium browser probe **1/1** in [`money-format-browser.spec.ts`](../../tests/e2e/money-format-browser.spec.ts). The browser assertion covers Turkish large cents, carry, negative halfway rounding, Indian grouping and Arabic locale output.
- The combined i18n and billing-list focused run passed **19/19**. [`BillingListContinuation.test.tsx`](../../web/apps/backoffice/src/billing/BillingListContinuation.test.tsx) verifies displayed large settlement/reimbursement amounts and continuation behavior across a 100-row page, including a page containing only excluded draft reimbursements.
- Independent `recent_ui_review_sol` review approved the bounds, rounding, locale handling and absence of decimal-string-to-floating-point conversion; the reviewer did not rerun the tests.

The final frontend run later passed **1,287/1,287** tests across 172 files; the initial 1,284/1,287 run's three failures were corrected in test fixtures/assertions only. The final receipt is [`frontend-accepted.json`](../../tmp/overnight-20261110/frontend-accepted.json), summarized in the [RC3 closeout](../../tmp/bioindex-deployment/review-desk-closeout.json). The focused O12 checks and independent review remain as described above; they are not added to the full-suite count. This is still a display-only result, not backend arithmetic or institutional acceptance.

## Limits

This is a display-only result. It does not establish backend decimal correctness, input-entry precision, financial calculation correctness, settlement, payment, or full application acceptance. A `number` input may already have lost precision before `formatMoney` receives it.
