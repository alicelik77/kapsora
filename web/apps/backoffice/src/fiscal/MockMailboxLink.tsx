import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { directoryContextKey, useOps } from '../api';

export function MockMailboxLink() {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canManage = usePermission('fiscal.mock.manage');
  const capability = useQuery({
    queryKey: ['fiscal-mock-capability', tenantId, context],
    queryFn: () => ops.fiscalMock.capability(tenantId),
    enabled: canManage,
    retry: false,
  });
  if (!canManage || capability.isError || !capability.data?.enabled) return null;
  return (
    <Link className="text-sm underline" to="/fiscal/mock-mailboxes">
      {t('fiscalMock.open')}
    </Link>
  );
}
