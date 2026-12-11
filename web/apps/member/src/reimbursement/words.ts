export { reimbursementTone } from '@kapsora/api-client';

/** A cached clean result cannot authorize Send while its fresh read is pending or failed. */
export function receiptReadyForSubmission(state: {
  documentId: string | null | undefined;
  scanStatus: string | null;
  isSuccess: boolean;
  isFetching: boolean;
}): boolean {
  return !!state.documentId && state.isSuccess && !state.isFetching && state.scanStatus === 'CLEAN';
}

/** The account as typed, with every space and dash gone; the server validates the rest. */
export function normalizeAccount(raw: string): string {
  return raw.replace(/[\s-]/g, '').toUpperCase();
}
