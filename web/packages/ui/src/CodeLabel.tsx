import { useTranslation } from '@kapsora/i18n';

import { cn } from './cn';

/** The closed product vocabularies whose codes have words under `codes.<vocabulary>`. */
export type CodeVocabulary = 'decisionReasons' | 'documentTypes' | 'reportTypes' | 'networkTiers';

/**
 * A code from a closed vocabulary, read as words: "MEDICALLY_NECESSARY" is "Tıbbi gereklilik".
 * A code the product has no words for is still shown, as the code itself in monospace, so a
 * tenant's own reason or document type is never hidden — it is the identity of the record.
 */
export function CodeLabel({
  vocabulary,
  code,
  className,
}: {
  vocabulary: CodeVocabulary;
  code: string | null | undefined;
  className?: string;
}) {
  const { t } = useTranslation();
  if (!code) return <span className={className}>—</span>;
  const words = t(`codes.${vocabulary}.${code}`, { defaultValue: '' });
  if (words) return <span className={className}>{words}</span>;
  return <code className={cn('font-mono text-xs', className)}>{code}</code>;
}
