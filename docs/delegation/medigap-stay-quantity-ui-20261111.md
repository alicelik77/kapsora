# MEDIGAP stay quantity UI — 2026-11-11

## Delivered

- Typed API client operations for versioned stay quantity profiles and stay billable services, including provider-scoped published profile choices, ETags, and idempotent writes.
- Program detail configuration panel for service-specific explicit quantity or inclusive civil-day rules. It uses a named service selector, tenant time zone, effective dates, source reference, and maker/checker publication. A missing tenant zone is shown as an input to resolve, not silently assumed to be Istanbul.
- Provider stay detail editor for primary and ancillary services. It selects only published service choices, uses the admission request to identify the required primary service, offers scoped approved authorization references for ancillary services, and omits dates for explicit quantity. Inclusive rows send civil dates. Frozen rows show the server's billing and entitlement quantities separately. The editor uses the stay row version and sends the same sensitive-access purpose as the parent stay.
- MSW handlers for quantity profiles, scoped stay rows and choices, program admission service, provision template policy, electronic invoice number, and provider e-invoice capability. Invalid invoice claim-source routes no longer mount the electronic-number panel.

## Verification

- Root Vitest configuration: 5 targeted files, 43 tests passed across provider invoice lifecycle, m7 allocation, stay quantity editor (explicit, inclusive, sensitive-purpose), stay state, and backoffice profile panel.
- API client, provider, and backoffice TypeScript typechecks passed.
- Root inspected desktop and 390 px program profile layout; no overflow reported. Final full browser and server acceptance remain under root's integration run.

## Scope

- Backend profile publication, quantity calculation, and immutable freeze are owned by the Q source contract package. The UI displays server-derived quantities and does not calculate the entitlement debit.
