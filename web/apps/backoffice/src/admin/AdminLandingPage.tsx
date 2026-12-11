import { useSession } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { EmptyState, PageHeader } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';
import { Fragment } from 'react';
import { directoryContextKey } from '../api';
import { AdminUsersPage } from './AdminUsersPage';

/** Management's landing admits each server capability independently. */
export function AdminLandingPage() {
  const { t } = useTranslation();
  const canReadUsers = useSession((s) => s.activeTenant?.canReadTenantUsers === true);
  const canReadSettings = useSession((s) => s.activeTenant?.canReadTenantSettings === true);
  const canReadPolicy = useSession((s) => s.activeTenant?.canReadHealthFinancePolicy === true);
  const context = useSession(directoryContextKey);
  if (!canReadUsers && !canReadSettings && !canReadPolicy)
    return <EmptyState title={t('problems.PERMISSION_DENIED')} />;
  return (
    <Fragment key={context}>
      {!canReadUsers && (
        <PageHeader title={t('nav.admin')} description={t('tenantSettings.managementIntro')} />
      )}
      {!canReadUsers && canReadSettings && (
        <Link
          to="/admin/tenant-settings"
          className="text-primary mt-4 inline-block text-sm font-medium underline-offset-4 hover:underline focus-visible:underline"
        >
          {t('tenantSettings.title')}
        </Link>
      )}
      {!canReadUsers && canReadPolicy && (
        <Link
          to="/admin/health-finance-policy"
          className="text-primary mt-4 ml-4 inline-block text-sm font-medium underline-offset-4 hover:underline focus-visible:underline"
        >
          {t('healthFinancePolicy.title')}
        </Link>
      )}
      {canReadSettings && (
        <Link
          to="/admin/medical-report-detail-schemas"
          className="text-primary mt-4 ml-4 inline-block text-sm font-medium underline-offset-4 hover:underline focus-visible:underline"
        >
          Rapor ayrıntı şemaları
        </Link>
      )}
      {canReadUsers && <AdminUsersPage />}
    </Fragment>
  );
}
