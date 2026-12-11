# MEDIGAP billing closure receipt — 11 November 2026

## Delivered

- MED-INV-003: server-generated, downloadable Turkish PDF summary for a scoped invoice. The output explicitly says it is a Kapsora summary and is not a fiscal invoice or e-invoice. The provider invoice detail page exposes the download.
- MED-BATCH-006: server-generated, downloadable batch summary PDF, including its invoice lines and totals, exposed on the provider batch detail page. It is not a fiscal invoice.
- MED-INV-004: separately stored electronic invoice number, independent of `invoice_number`. A scoped `invoice.manage` operator can enter it manually with `If-Match`; append-only change history records prior/new values and actor. The number is optional, including for providers without an e-invoice capability. Terminal invoice states reject changes.
- MED-INV-005: versioned provider e-invoice capability with effective date, source reference, maker/checker activation and step-up. An activated version can configure copying the existing invoice reference to the electronic number at submission; no active version leaves automatic copying off. Backoffice provider capabilities tab exposes create and activate.
- Provider routes resolve the existing provider *profile* ID to the tenant organization relationship before applying `provider.manage` scope. A foreign relationship is refused.

## Proof

`KAPSORA_TEST_ADMIN_DATABASE_URL=postgres://postgres@127.0.0.1:56432/postgres?sslmode=disable go test -count=1 -run 'TestElectronicNumberRequiresActivatedProviderCapabilityAndKeepsInvoiceReference|TestElectronicCapabilityProviderRouteResolvesProfileIdentity|TestConfiguredCopyOnSubmitUsesInvoiceReferenceOnlyAfterActivation' -v ./internal/billing/application` passed against isolated PG18. These tests exercise migrations, manual entry before/after configuration, second-actor activation, stale writes, foreign scope, reference separation, automatic copying, and real `%PDF-` invoice/batch bytes.

`pnpm --filter @kapsora/provider typecheck` and `pnpm --filter @kapsora/backoffice typecheck` passed.

Synthetic [invoice PDF](../../tmp/medigap-completion-20261111/provision/invoice.pdf) rendered to one page and [batch PDF](../../tmp/medigap-completion-20261111/provision/batch.pdf) to three pages; PNG visual inspection found legible Turkish labels and no overlap. `TestPrintedAmountPreservesPrecision` passed. Invoice summary reads its optional electronic number against the same invoice row version, retrying a concurrent change before rendering.

## Boundary

The PDFs are operational summaries; they do not issue fiscal invoices, apply an official electronic signature, or connect to a tax authority. The e-invoice number is a locally maintained field, with optional copying from the invoice reference only when a provider capability explicitly enables it. Accounting and live connectors remain outside this package.
