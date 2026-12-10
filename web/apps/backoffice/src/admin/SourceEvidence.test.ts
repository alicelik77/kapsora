import { expect, it } from 'vitest';
import {
  emptySourceEvidence,
  sourceCoverage,
  validEvidenceUrl,
  validateSourceEvidence,
} from './SourceEvidence';

const valid = () => ({
  ...emptySourceEvidence(),
  sourceId: 'LOCAL-PDF-1',
  title: 'Pilot document',
  revision: '1.9',
  sha256: 'a'.repeat(64),
  locator: 'p. 19',
  sourceRuleId: 'MED-BATCH-001',
  basis: 'PROJECT_BASELINE' as const,
});

it('requires exact source identity and an interpretation note without claiming source verification', () => {
  expect(validateSourceEvidence([valid()])).toBeNull();
  expect(sourceCoverage([])).toBe('UNREFERENCED');
  expect(sourceCoverage([valid()])).toBe('REFERENCED');
  expect(validateSourceEvidence([{ ...valid(), basis: 'INTERPRETATION' }])).toBe('invalid');
  expect(
    validateSourceEvidence([{ ...valid(), basis: 'INTERPRETATION', note: 'Local mapping only' }]),
  ).toBeNull();
  expect(
    sourceCoverage([{ ...valid(), basis: 'INTERPRETATION', note: 'Local mapping only' }]),
  ).toBe('INTERPRETATION_PRESENT');
  expect(validateSourceEvidence([{ ...valid(), sha256: 'A'.repeat(64) }])).toBe('invalid');
  expect(validateSourceEvidence([{ ...valid(), title: '🧾'.repeat(256) }])).toBeNull();
  expect(validateSourceEvidence([{ ...valid(), title: '🧾'.repeat(257) }])).toBe('invalid');
  expect(validateSourceEvidence([{ ...valid(), title: 'broken\uD800' }])).toBe('invalid');
  expect(validateSourceEvidence([valid(), valid()])).toBe('duplicate');
  expect(
    validateSourceEvidence(
      Array.from({ length: 17 }, (_, i) => ({ ...valid(), locator: `p. ${i}` })),
    ),
  ).toBe('limit');
});

it('accepts only plain public HTTPS URLs without credentials, query or fragment', () => {
  expect(validEvidenceUrl('https://example.org/rules.pdf')).toBe(true);
  for (const url of [
    'http://example.org/rules.pdf',
    'https://user@example.org/file',
    'https://example.org/file?token=x',
    'https://example.org/file#page=1',
    'https://example.org/file?',
    'https://example.org/file#',
    'https://example.org/file?#',
    'https://example.org/file%ZZ',
    'https://example.org/özeti',
    'https://example.org/file name',
  ]) {
    expect(validEvidenceUrl(url)).toBe(false);
  }
});
