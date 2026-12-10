import type { PolicySourceCoverage, PolicySourceEvidence } from '../health-finance-policy';

const key = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;
const hash = /^[0-9a-f]{64}$/;
const hasControls = (value: string) =>
  Array.from(value).some((character) => {
    const code = character.codePointAt(0)!;
    return code <= 0x1f || (code >= 0x7f && code <= 0x9f);
  });
const sourceUrl = /^https:\/\/[A-Za-z0-9.-]+(:[0-9]+)?(\/[^?#]*)?$/u;
const validUnicode = (value: string) =>
  !/(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]|[\uD800-\uDBFF](?![\uDC00-\uDFFF])/u.test(value);
const runeLength = (value: string) => Array.from(value).length;

export function sourceCoverage(entries: PolicySourceEvidence[]): PolicySourceCoverage {
  return !entries.length
    ? 'UNREFERENCED'
    : entries.some((entry) => entry.basis === 'INTERPRETATION')
      ? 'INTERPRETATION_PRESENT'
      : 'REFERENCED';
}

export function sourceEvidenceOf(
  raw: unknown,
  eligibility: boolean,
): PolicySourceEvidence[] | null {
  if (raw === undefined) return [];
  if (!Array.isArray(raw) || raw.length > 16) return null;
  const seen = new Set<string>();
  const values: PolicySourceEvidence[] = [];
  for (const value of raw) {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
    const item = value as Record<string, unknown>;
    const allowed = [
      'sourceId',
      'title',
      'revision',
      'sha256',
      'locator',
      'sourceRuleId',
      'basis',
      'note',
      'url',
      ...(eligibility ? ['ruleId'] : []),
    ];
    if (Object.keys(item).some((field) => !allowed.includes(field))) return null;
    if (
      !key.test(String(item.sourceId)) ||
      !key.test(String(item.sourceRuleId)) ||
      !hash.test(String(item.sha256))
    )
      return null;
    if (!['PROJECT_BASELINE', 'INTERPRETATION', 'SYNTHETIC'].includes(String(item.basis)))
      return null;
    for (const [field, limit] of [
      ['title', 256],
      ['revision', 128],
      ['locator', 256],
    ] as const) {
      const text = item[field];
      if (
        typeof text !== 'string' ||
        !text.trim() ||
        text.trim() !== text ||
        runeLength(text) > limit ||
        hasControls(text) ||
        !validUnicode(text)
      )
        return null;
    }
    if (
      item.note !== undefined &&
      (typeof item.note !== 'string' ||
        runeLength(item.note) > 1000 ||
        hasControls(item.note) ||
        !validUnicode(item.note) ||
        item.note.trim() !== item.note)
    )
      return null;
    if (item.basis === 'INTERPRETATION' && (typeof item.note !== 'string' || !item.note.trim()))
      return null;
    if (item.url !== undefined && item.url !== '') {
      if (
        typeof item.url !== 'string' ||
        !validUnicode(item.url) ||
        hasControls(item.url) ||
        new TextEncoder().encode(item.url).length > 2048 ||
        !sourceUrl.test(item.url) ||
        Array.from(item.url).some(
          (character) => character.codePointAt(0)! > 127 || /\s/u.test(character),
        ) ||
        /%(?![0-9a-fA-F]{2})/u.test(item.url) ||
        item.url.trim() !== item.url
      )
        return null;
      try {
        const url = new URL(item.url);
        if (
          url.protocol !== 'https:' ||
          !url.hostname ||
          url.username ||
          url.password ||
          url.search ||
          url.hash
        )
          return null;
      } catch {
        return null;
      }
    }
    if (eligibility && (typeof item.ruleId !== 'string' || !/^[0-9a-f-]{36}$/i.test(item.ruleId)))
      return null;
    const tuple = JSON.stringify([
      item.ruleId ?? '',
      item.sourceId,
      item.sourceRuleId,
      item.locator,
    ]);
    if (seen.has(tuple)) return null;
    seen.add(tuple);
    const normalized = { ...item };
    if (normalized.note === '') delete normalized.note;
    if (normalized.url === '') delete normalized.url;
    values.push(normalized as PolicySourceEvidence);
  }
  return values;
}
