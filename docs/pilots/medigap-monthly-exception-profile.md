# MED-BATCH-002 configuration candidate

Source: `MEDIGAP_ST_KK.pdf`, accepted revision 1.9, page 19, SHA-256 `259a252fabc218367443e34acc0b92ad8063f4ead573d8615797af49348df1d0`. The source says that when fewer than 50 invoices were formed in a month, the following month's unbatched invoices can be batched regardless of count. It does not define “formed,” a status denominator, a payer/provider cohort, the treatment of already batched invoices, or which of the ordinary minimum and maximum limits is waived.

This is a **draft project profile** for the existing `monthly-invoice-count-v1` capability. It is not activated and carries no claim of bank approval. A maker must choose a real payer and effective interval, attach source evidence and publish the complete eligibility schedule; a separate checker must review the factual preview and activate the monthly capability. No payer ID, institutional code, or fee is embedded in product code.

| Dimension | Candidate value | Basis |
|---|---|---|
| Exclusive threshold | `50` | PDF p. 19: fewer than 50 |
| Source relation | `PREVIOUS_CALENDAR_MONTH` | PDF p. 19: following month |
| Count date | `CREATED_LOCAL_DATE` | Product interpretation of “formed”; invoice date is an available alternative |
| Counted statuses | `SUBMITTED`, `IN_BATCH`, `RETURNED`, `APPROVED`, `PARTIALLY_APPROVED`, `REJECTED`, `SETTLED` | Product interpretation; draft and cancelled excluded; seven ordinary statuses required by v1 |
| Cohort | `SAME_PROVIDER_PAYER_DOMAIN_CURRENCY` | Product interpretation; provider-wide alternative is available |
| Population grouping | `NONE` | Product interpretation; exact health-case grouping is an available alternative |
| Counting unit and timing | `INVOICE_ROWS`, `COMMAND_SNAPSHOT` | Existing engine; separate invoice rows count separately and statuses are read at the command's repeatable-read snapshot |
| Selected batch members | `ALL_MEMBERS_SOURCE_MONTH` | Product interpretation; every selected invoice must be from the prior calendar month; mixed source months do not get the exception |
| Prior batching | A prior `IN_BATCH` invoice remains in the **population** if it has the selected status. The **selected target members** must pass existing batch membership checks; a live batch member cannot be selected again. | Product interpretation; source is silent about denominator and repeated batches |
| Waiver | `BOTH` | Product interpretation of “regardless of count”; `MINIMUM` and `MAXIMUM` are separate supported choices |
| Grouping and currency | Same payer, domain and currency; same provider for this candidate | Product interpretation |
| History basis | Current command snapshot, with sealed source membership/witness proof | No historical month-close guarantee is claimed |

For an October 2026 source / November 2026 target example, the administrator enters one payer-scoped `BatchEligibilityRule` with `effectiveFrom: 2026-11-01`, `grouping: NONE`, a carry-over interval `2026-10-01`–`2026-10-31` to `2026-11-01`–`2026-11-30`, and the following `monthlyCountException`:

```json
{
  "definitionVersion": "monthly-invoice-count-v1",
  "dateBasis": "CREATED_LOCAL_DATE",
  "cohort": "SAME_PROVIDER_PAYER_DOMAIN_CURRENCY",
  "populationGrouping": "NONE",
  "statuses": ["SUBMITTED", "IN_BATCH", "RETURNED", "APPROVED", "PARTIALLY_APPROVED", "REJECTED", "SETTLED"],
  "countMode": "INVOICE_ROWS",
  "populationTiming": "COMMAND_SNAPSHOT",
  "sourceRelation": "PREVIOUS_CALENDAR_MONTH",
  "memberMode": "ALL_MEMBERS_SOURCE_MONTH",
  "thresholdExclusive": 50,
  "waive": "BOTH"
}
```

The source evidence editor should record `sourceId: MEDIGAP_ST_KK`, `sourceRuleId: MED-BATCH-002`, `revision: 1.9`, the SHA-256 above, and `locator: p. 19`. Enter the threshold/following-month claim as `PROJECT_BASELINE`; enter the unresolved choices in a separate `INTERPRETATION` entry with the explicit note from the table. Source evidence is advisory provenance, not an activation shortcut.

The administrator's factual preview reports the selected definition, source month, population count, original/effective bounds, and reason. For the candidate: 49 source rows satisfies `< 50`, while 50 does not. If ordinary bounds are 50–100, a 49-row next-month batch gets effective bounds 1–5000; a 101-row batch at a source count of 50 retains 50–100 and is refused. The sample dates and choices require operator review before an operational publication.
