import type { Claim, ClaimInvoiceReadiness, ProviderEarnings } from '@kapsora/api-client';
import { describe, expect, it } from 'vitest';

import {
  MAX_SELECTED_CLAIMS,
  parseSelectedClaims,
  verifyInvoicePreparation,
} from './invoicePreparation';

const provider = '11111111-1111-4111-8111-111111111111';
const first = '22222222-2222-4222-8222-222222222222';
const second = '33333333-3333-4333-8333-333333333333';

function fixture(ids = [first, second]) {
  const earnings = {
    providerOrganizationId: provider,
    currencies: [{ currencyCode: 'EUR', invoiceableClaimIds: ids }],
  } as ProviderEarnings;
  const rows = ids.map((id, index) => ({
    claim: { id, providerOrganizationId: provider, reference: `CLM-${index + 1}` } as Claim,
    readiness: {
      claimId: id,
      currencyCode: 'EUR',
      approvedTotal: String(125 + index),
      ready: true,
      blockers: [],
    } as unknown as ClaimInvoiceReadiness,
  }));
  return { earnings, rows };
}

describe('selected invoice preparation', () => {
  it('normalizes UUID case and deduplicates valid entries without hiding malformed or empty entries', () => {
    expect(parseSelectedClaims(`${first.toUpperCase()}, ${first},${second}`)).toEqual({
      ids: [first, second],
      error: null,
    });
    expect(parseSelectedClaims('')).toMatchObject({ error: 'empty' });
    expect(parseSelectedClaims(`${first},`)).toMatchObject({ error: 'invalid' });
    expect(parseSelectedClaims(`${first},wrong`)).toMatchObject({ error: 'invalid' });
  });

  it('bounds UI work before claim reads', () => {
    const ids = Array.from(
      { length: MAX_SELECTED_CLAIMS + 1 },
      (_, n) => `22222222-2222-4222-8222-${String(n).padStart(12, '0')}`,
    );
    expect(parseSelectedClaims(ids.join(','))).toMatchObject({ error: 'limit' });
  });

  it('accepts an exact, invoiceable same-currency selection and uses readiness figures', () => {
    const { earnings, rows } = fixture();
    expect(verifyInvoicePreparation(provider, [first, second], undefined, earnings, rows)).toEqual({
      currencyCode: 'EUR',
      claims: [
        { id: first, reference: 'CLM-1', approvedTotal: '125', currencyCode: 'EUR' },
        { id: second, reference: 'CLM-2', approvedTotal: '126', currencyCode: 'EUR' },
      ],
    });
    expect(() =>
      verifyInvoicePreparation(provider, [first, second], 'TRY', earnings, rows),
    ).toThrow('currency');
  });

  it('rejects mismatched provider, ids, membership, currency, and readiness', () => {
    const { earnings, rows } = fixture();
    earnings.providerOrganizationId = first;
    expect(() =>
      verifyInvoicePreparation(provider, [first, second], 'EUR', earnings, rows),
    ).toThrow('provider');
    earnings.providerOrganizationId = provider;
    rows[0]!.readiness.claimId = second;
    expect(() =>
      verifyInvoicePreparation(provider, [first, second], 'EUR', earnings, rows),
    ).toThrow('identity');
    rows[0]!.readiness.claimId = first;
    earnings.currencies[0]!.invoiceableClaimIds = [first];
    expect(() =>
      verifyInvoicePreparation(provider, [first, second], 'EUR', earnings, rows),
    ).toThrow('unavailable');
    earnings.currencies[0]!.invoiceableClaimIds = [first, second];
    rows[0]!.readiness.currencyCode = 'TRY';
    expect(() =>
      verifyInvoicePreparation(provider, [first, second], 'EUR', earnings, rows),
    ).toThrow('currency');
    rows[0]!.readiness.currencyCode = 'EUR';
    rows[0]!.readiness.approvedTotal = '0';
    expect(() =>
      verifyInvoicePreparation(provider, [first, second], 'EUR', earnings, rows),
    ).toThrow('readiness');
  });
});
