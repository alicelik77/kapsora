# MEDIGAP list search filters — 2026-11-11

## Delivered

- Service requests, invoices, and batches accept `createdDateFrom`, `createdDateTo`, and `creatorId` filters. Dates are inclusive tenant-local calendar days. SQL uses the next local midnight as the exclusive upper bound, preserving PostgreSQL microsecond precision and daylight-saving boundaries. Existing request timestamp, invoice date, and batch period filters retain their meanings.
- Each list has a scoped `/creators` picker with case-insensitive name search, pagination, and exact actor ID lookup for restoring a selected name from a filtered URL. Picker SQL derives options only from records visible under the same list scope; it does not expose the tenant-wide actor directory.
- Provider request, invoice, and batch lists and backoffice request and batch review lists provide created-day and creator filters. Request and invoice lists preserve filters in URLs and reset page cursors on filter changes; batch review does likewise. Provider batch filters are local to the page.
- The typed API client exposes all three creator picker routes and list parameters. Root owns the OpenAPI, generated types, router, and SQLC generation.

## Verification

- PG18 isolated database (`127.0.0.1:56432`): `go test -count=1 -run 'TestCreatedDayAndCreatorSearchRespectRequestProviderScope|TestInvoiceAndBatchCreatedDayCreatorFiltersAreScoped' ./internal/servicerequest/application ./internal/billing/application` passed. Tests cover Istanbul calendar boundaries, creator filtering, picker pagination, exact selected actor lookup, and foreign provider denial including guessed actor ID.
- Provider invoice list UI: 7/7 passed, including URL reload selected-name display and cursor reset with dates and creator. Provider request list UI: 2/2 passed. Backoffice batch review list UI: 8/8 passed.
- Provider and backoffice typechecks passed after UI wiring. A later concurrent P4 mock edit caused unrelated nullable-body errors in `web/packages/api-client/src/mocks/medical-report-handlers.ts`; root and P4 owner were notified.

## Boundaries

- Search is by record creator, not by last editor or decision maker. Creator options are limited to records within the caller's current read scope.
