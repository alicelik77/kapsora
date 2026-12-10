import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { directoryContextKey, useOps } from '../api';

export function SyntheticMatchLink() {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canMock = usePermission('fiscal.mock.manage');
  const canRead = usePermission('fiscal.edocument.read');
  const canMatch = usePermission('fiscal.edocument.match');
  const enabled = canMock && canRead && canMatch;
  const catalog = useQuery({
    queryKey: ['fiscal-match-catalog', tenantId, context],
    queryFn: () => ops.fiscalMatching.catalog(tenantId),
    enabled,
    retry: false,
  });
  if (!enabled || catalog.isError || !catalog.data?.items.length) return null;
  return (
    <Link className="text-sm underline" to="/fiscal/mock-match-cohorts">
      {t('fiscalMatch.open')}
    </Link>
  );
}
