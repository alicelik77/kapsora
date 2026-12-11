import type {
  FiscalRevocationEvidence,
  FiscalSignatureCapability,
  FiscalSignatureEvidence,
} from '@kapsora/api-client';
import { expect, it } from 'vitest';
import {
  currentRevocationHistory,
  matchesCurrentSignature,
  sameInstant,
} from './RevocationVerificationSection';

const raw = 'a'.repeat(64);
const signature = {
  id: 'sig-1',
  rawSha256: raw,
  integrity: 'PASS',
  signer: 'PASS',
  fixtureKey: 'signed-invoice-v2',
  fixtureSha256: 'b'.repeat(64),
  policySha256: 'c'.repeat(64),
  evaluationAt: '2026-11-12T12:00:00Z',
} as FiscalSignatureEvidence;
const capability = {
  revocation: {
    enabled: true,
    fixtureSha256: signature.fixtureSha256,
    evaluationTime: signature.evaluationAt,
    policy: { policySha256: signature.policySha256 },
  },
} as FiscalSignatureCapability;

it('requires exact v2 PASS/PASS signature, source, policy, fixture and test time', () => {
  expect(matchesCurrentSignature(signature, raw, capability)).toBe(true);
  expect(
    matchesCurrentSignature(
      { ...signature, evaluationAt: '2026-11-12T15:00:00+03:00' },
      raw,
      capability,
    ),
  ).toBe(true);
  expect(matchesCurrentSignature({ ...signature, integrity: 'REJECT' }, raw, capability)).toBe(
    false,
  );
  expect(matchesCurrentSignature({ ...signature, signer: 'REJECT' }, raw, capability)).toBe(false);
  expect(
    matchesCurrentSignature({ ...signature, fixtureKey: 'signed-invoice-v1' }, raw, capability),
  ).toBe(false);
  expect(matchesCurrentSignature({ ...signature, evaluationAt: 'invalid' }, raw, capability)).toBe(
    false,
  );
  expect(matchesCurrentSignature(signature, 'd'.repeat(64), capability)).toBe(false);
  expect(
    matchesCurrentSignature({ ...signature, policySha256: 'd'.repeat(64) }, raw, capability),
  ).toBe(false);
  expect(
    matchesCurrentSignature({ ...signature, fixtureSha256: 'd'.repeat(64) }, raw, capability),
  ).toBe(false);
  expect(
    matchesCurrentSignature(
      { ...signature, evaluationAt: '2026-11-12T13:00:00Z' },
      raw,
      capability,
    ),
  ).toBe(false);
  expect(
    matchesCurrentSignature(signature, raw, {
      ...capability,
      revocation: { ...capability.revocation, enabled: false },
    }),
  ).toBe(false);
});

it('shows only evidence bound to the current signature and source', () => {
  const good = {
    id: 'crl-1',
    rawSha256: raw,
    policySha256: signature.policySha256,
    signatureEvidenceId: signature.id,
    evaluationAt: signature.evaluationAt,
    outcome: 'GOOD',
  } as FiscalRevocationEvidence;
  const rows = [
    good,
    { ...good, id: 'crl-2', rawSha256: 'd'.repeat(64) },
    { ...good, id: 'crl-3', policySha256: 'd'.repeat(64) },
    { ...good, id: 'crl-4', signatureEvidenceId: 'sig-2' },
    { ...good, id: 'crl-5', evaluationAt: '2026-11-13T12:00:00Z' },
  ];
  expect(currentRevocationHistory(rows, signature, raw)).toEqual([good]);
  expect(
    currentRevocationHistory(
      [{ ...good, evaluationAt: '2026-11-12T15:00:00+03:00' }],
      signature,
      raw,
    ),
  ).toHaveLength(1);
  expect(currentRevocationHistory(rows, undefined, raw)).toEqual([]);
});

it('compares only valid equivalent instants', () => {
  expect(sameInstant('2026-11-12T15:00:00+03:00', '2026-11-12T12:00:00Z')).toBe(true);
  expect(sameInstant('2026-11-12T15:00:01+03:00', '2026-11-12T12:00:00Z')).toBe(false);
  expect(sameInstant('invalid', 'invalid')).toBe(false);
});
