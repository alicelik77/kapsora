import { Button, FormField, Input, Select } from '@kapsora/ui';
import { useTranslation } from '@kapsora/i18n';
import type { PolicySourceEvidence } from '@kapsora/api-client';

export type SourceEvidenceEntry = {
  sourceId: string;
  title: string;
  revision: string;
  sha256: string;
  locator: string;
  sourceRuleId: string;
  basis: 'PROJECT_BASELINE' | 'INTERPRETATION' | 'SYNTHETIC' | '';
  note?: string;
  url?: string;
};

export const emptySourceEvidence = (): SourceEvidenceEntry => ({
  sourceId: '',
  title: '',
  revision: '',
  sha256: '',
  locator: '',
  sourceRuleId: '',
  basis: '',
  note: '',
  url: '',
});

const sourceKey = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;
const sha256 = /^[0-9a-f]{64}$/;
const hasControls = (value: string) =>
  Array.from(value).some((character) => {
    const code = character.codePointAt(0)!;
    return code <= 0x1f || (code >= 0x7f && code <= 0x9f);
  });
const sourceUrl = /^https:\/\/[A-Za-z0-9.-]+(:[0-9]+)?(\/[^?#]*)?$/u;
const validUnicode = (value: string) =>
  !/(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]|[\uD800-\uDBFF](?![\uDC00-\uDFFF])/u.test(value);
const runeLength = (value: string) => Array.from(value).length;

export function validEvidenceUrl(value: string) {
  if (
    !value ||
    new TextEncoder().encode(value).length > 2048 ||
    !validUnicode(value) ||
    !sourceUrl.test(value) ||
    Array.from(value).some(
      (character) => character.codePointAt(0)! > 127 || /\s/u.test(character),
    ) ||
    /%(?![0-9a-fA-F]{2})/u.test(value) ||
    hasControls(value) ||
    value.trim() !== value
  )
    return false;
  try {
    const url = new URL(value);
    return (
      url.protocol === 'https:' &&
      !!url.hostname &&
      !url.username &&
      !url.password &&
      !url.search &&
      !url.hash
    );
  } catch {
    return false;
  }
}

export function validateSourceEvidence(entries: SourceEvidenceEntry[]): string | null {
  if (entries.length > 16) return 'limit';
  const seen = new Set<string>();
  for (const entry of entries) {
    const required = [entry.title, entry.revision, entry.locator];
    if (
      !sourceKey.test(entry.sourceId) ||
      !sourceKey.test(entry.sourceRuleId) ||
      !sha256.test(entry.sha256) ||
      required.some(
        (value) =>
          !value.trim() || value.trim() !== value || hasControls(value) || !validUnicode(value),
      ) ||
      runeLength(entry.title) > 256 ||
      runeLength(entry.revision) > 128 ||
      runeLength(entry.locator) > 256 ||
      !['PROJECT_BASELINE', 'INTERPRETATION', 'SYNTHETIC'].includes(entry.basis) ||
      runeLength(entry.note ?? '') > 1000 ||
      !validUnicode(entry.note ?? '') ||
      hasControls(entry.note ?? '') ||
      (entry.note && entry.note.trim() !== entry.note) ||
      (entry.basis === 'INTERPRETATION' && !entry.note?.trim()) ||
      (entry.url && !validEvidenceUrl(entry.url))
    )
      return 'invalid';
    const tuple = JSON.stringify([entry.sourceId, entry.sourceRuleId, entry.locator]);
    if (seen.has(tuple)) return 'duplicate';
    seen.add(tuple);
  }
  return null;
}

export function sourceCoverage(entries: readonly SourceEvidenceEntry[]) {
  if (!entries.length) return 'UNREFERENCED';
  return entries.some((entry) => entry.basis === 'INTERPRETATION')
    ? 'INTERPRETATION_PRESENT'
    : 'REFERENCED';
}

/** Call only after validateSourceEvidence has accepted the editor entries. */
export function completeSourceEvidence(entry: SourceEvidenceEntry): PolicySourceEvidence {
  return {
    sourceId: entry.sourceId,
    title: entry.title,
    revision: entry.revision,
    sha256: entry.sha256,
    locator: entry.locator,
    sourceRuleId: entry.sourceRuleId,
    basis: entry.basis as PolicySourceEvidence['basis'],
    ...(entry.note ? { note: entry.note } : {}),
    ...(entry.url ? { url: entry.url } : {}),
  };
}

export function SourceEvidenceEditor({
  entries,
  onChange,
  remaining = 16,
}: {
  entries: SourceEvidenceEntry[];
  onChange: (entries: SourceEvidenceEntry[]) => void;
  remaining?: number;
}) {
  const { t } = useTranslation();
  const patch = (index: number, change: Partial<SourceEvidenceEntry>) =>
    onChange(entries.map((entry, i) => (index === i ? { ...entry, ...change } : entry)));
  return (
    <div className="space-y-3" data-testid="source-evidence-editor">
      <p className="text-fg-muted text-sm">{t('healthFinancePolicy.sourceEvidence.explanation')}</p>
      {entries.map((entry, index) => (
        <fieldset key={index} className="border-line rounded border p-3 space-y-2">
          <legend className="font-medium">
            {t('healthFinancePolicy.sourceEvidence.entry')} {index + 1}
          </legend>
          <div className="grid gap-2 sm:grid-cols-2">
            {(
              [
                'sourceId',
                'title',
                'revision',
                'sha256',
                'locator',
                'sourceRuleId',
                'note',
                'url',
              ] as const
            ).map((key) => (
              <FormField key={key} label={t(`healthFinancePolicy.sourceEvidence.${key}`)}>
                <Input
                  value={entry[key] ?? ''}
                  maxLength={
                    {
                      sourceId: 128,
                      title: 512,
                      revision: 256,
                      sha256: 64,
                      locator: 512,
                      sourceRuleId: 128,
                      note: 2000,
                      url: 2048,
                    }[key]
                  }
                  onChange={(event) => patch(index, { [key]: event.target.value })}
                />
              </FormField>
            ))}
            <FormField label={t('healthFinancePolicy.sourceEvidence.basis')}>
              <Select
                value={entry.basis}
                placeholder={t('healthFinancePolicy.choose')}
                onChange={(event) =>
                  patch(index, { basis: event.target.value as SourceEvidenceEntry['basis'] })
                }
                options={(['PROJECT_BASELINE', 'INTERPRETATION', 'SYNTHETIC'] as const).map(
                  (value) => ({
                    value,
                    label: t(`healthFinancePolicy.sourceEvidence.bases.${value}`),
                  }),
                )}
              />
            </FormField>
          </div>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => onChange(entries.filter((_, i) => i !== index))}
          >
            {t('healthFinancePolicy.sourceEvidence.remove')}
          </Button>
        </fieldset>
      ))}
      <Button
        variant="secondary"
        size="sm"
        disabled={entries.length >= remaining}
        onClick={() => onChange([...entries, emptySourceEvidence()])}
      >
        {t('healthFinancePolicy.sourceEvidence.add')}
      </Button>
      {entries.length === 0 && (
        <p className="text-fg-muted text-xs">{t('healthFinancePolicy.sourceEvidence.removal')}</p>
      )}
    </div>
  );
}

export function SourceEvidenceSummary({
  entries,
  coverage,
}: {
  entries: readonly SourceEvidenceEntry[];
  coverage?: string;
}) {
  const { t } = useTranslation();
  const effective = coverage ?? sourceCoverage(entries);
  return (
    <div className="space-y-2 text-sm [word-break:normal]" data-testid="source-evidence-summary">
      <p>
        {t('healthFinancePolicy.sourceEvidence.coverage')}:{' '}
        {t(`healthFinancePolicy.sourceEvidence.coverageValues.${effective}`, {
          defaultValue: effective,
        })}
      </p>
      <p className="text-fg-muted text-xs">{t('healthFinancePolicy.sourceEvidence.advisory')}</p>
      {entries.map((entry, index) => (
        <div key={index} className="border-line break-words border-t pt-2">
          <p>
            {entry.title} · {entry.revision} · {entry.locator}
          </p>
          <p>
            {entry.sourceId} · {entry.sourceRuleId} ·{' '}
            {t(`healthFinancePolicy.sourceEvidence.bases.${entry.basis}`, {
              defaultValue: entry.basis,
            })}
          </p>
          <p className="break-all">SHA-256: {entry.sha256}</p>
          {entry.note && <p>{entry.note}</p>}
          {entry.url && validEvidenceUrl(entry.url) && (
            <a className="underline" href={entry.url} target="_blank" rel="noopener noreferrer">
              {t('healthFinancePolicy.sourceEvidence.openSource')}
            </a>
          )}
        </div>
      ))}
    </div>
  );
}
