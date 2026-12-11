import type { Claim, ClaimInvoiceReadiness, ProviderEarnings } from '@kapsora/api-client';

/** A UI transport bound, not an invoice policy. The server remains the authority. */
export const MAX_SELECTED_CLAIMS = 100;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;
const POSITIVE_DECIMAL = /^(?:0*[1-9]\d*|0*\.\d*[1-9]\d*|0*[1-9]\d*\.\d+)$/;

export function parseSelectedClaims(raw: string): {
  ids: string[];
  error: 'empty' | 'invalid' | 'limit' | null;
} {
  const parts = raw.split(',').map((part) => part.trim().toLowerCase());
  if (parts.some((part) => !UUID.test(part)))
    return { ids: [], error: parts.length === 1 && parts[0] === '' ? 'empty' : 'invalid' };
  const ids = [...new Set(parts)];
  return { ids, error: ids.length > MAX_SELECTED_CLAIMS ? 'limit' : null };
}

export interface PreparedClaim {
  id: string;
  reference: string;
  approvedTotal: string;
  currencyCode: string;
}

export interface PreparedInvoice {
  currencyCode: string;
  claims: PreparedClaim[];
}

export class PreparationError extends Error {
  constructor(
    public readonly reason: 'provider' | 'identity' | 'currency' | 'unavailable' | 'readiness',
  ) {
    super(reason);
  }
}

export function verifyInvoicePreparation(
  providerId: string,
  ids: string[],
  currencyHint: string | undefined,
  earnings: ProviderEarnings,
  rows: { claim: Claim; readiness: ClaimInvoiceReadiness }[],
): PreparedInvoice {
  if (earnings.providerOrganizationId.toLowerCase() !== providerId.toLowerCase())
    throw new PreparationError('provider');
  if (rows.length !== ids.length) throw new PreparationError('identity');
  const currencies = new Set<string>();
  const claims = rows.map(({ claim, readiness }, index) => {
    const id = ids[index]!;
    if (
      claim.id.toLowerCase() !== id ||
      readiness.claimId.toLowerCase() !== id ||
      claim.providerOrganizationId.toLowerCase() !== providerId.toLowerCase() ||
      !claim.reference.trim()
    )
      throw new PreparationError('identity');
    if (
      !readiness.ready ||
      readiness.blockers.length > 0 ||
      !POSITIVE_DECIMAL.test(readiness.approvedTotal) ||
      !readiness.currencyCode.trim()
    )
      throw new PreparationError('readiness');
    currencies.add(readiness.currencyCode);
    return {
      id,
      reference: claim.reference,
      approvedTotal: readiness.approvedTotal,
      currencyCode: readiness.currencyCode,
    };
  });
  if (currencies.size !== 1) throw new PreparationError('currency');
  const currencyCode = claims[0]!.currencyCode;
  if (currencyHint && currencyHint !== currencyCode) throw new PreparationError('currency');
  const matching = earnings.currencies.filter((bucket) => bucket.currencyCode === currencyCode);
  if (
    matching.length !== 1 ||
    !ids.every((id) =>
      matching[0]!.invoiceableClaimIds.some((candidate) => candidate.toLowerCase() === id),
    )
  ) {
    throw new PreparationError('unavailable');
  }
  return { currencyCode, claims };
}
