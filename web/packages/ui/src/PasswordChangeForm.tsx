import { useTranslation } from '@kapsora/i18n';
import { useState, type FormEvent } from 'react';
import { Button } from './Button';
import { Card } from './PageShell';
import { PasswordInput } from './PasswordInput';
import { ProblemAlert, type ProblemLike } from './ProblemAlert';

export function PasswordChangeForm({
  forced,
  onChange,
  onLogout,
}: {
  forced: boolean;
  onChange: (current: string, next: string) => Promise<void>;
  onLogout: () => void;
}) {
  const { t } = useTranslation();
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ProblemLike | null>(null);
  const [done, setDone] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || !current || Array.from(next).length < 12 || next !== confirm) return;
    setBusy(true);
    setError(null);
    try {
      await onChange(current, next);
      setDone(true);
    } catch (cause) {
      const candidate = cause as { problem?: ProblemLike };
      setError(
        candidate.problem ?? {
          code: 'NETWORK_ERROR',
          title: 'Password change could not be completed',
          status: 0,
          traceId: '',
        },
      );
    } finally {
      setCurrent('');
      setNext('');
      setConfirm('');
      setBusy(false);
    }
  }

  return (
    <main id="main" className="flex min-h-dvh items-center justify-center p-4">
      <Card className="w-full max-w-md">
        <h1 className="text-xl font-semibold">
          {t('auth.changePassword', { defaultValue: 'Change password' })}
        </h1>
        {forced && <p className="mt-2 text-sm">{t('auth.mustChangePassword')}</p>}
        {done && (
          <p role="status" className="mt-3 text-sm">
            {t('auth.passwordChanged', {
              defaultValue: 'Password changed. Other sessions were signed out.',
            })}
          </p>
        )}
        <form className="mt-5 grid gap-4" onSubmit={(event) => void submit(event)}>
          <label className="grid gap-1 text-sm font-medium">
            {t('auth.currentPassword', { defaultValue: 'Current password' })}
            <PasswordInput
              autoComplete="current-password"
              value={current}
              onChange={(event) => setCurrent(event.target.value)}
              disabled={busy}
              required
            />
          </label>
          <label className="grid gap-1 text-sm font-medium">
            {t('auth.newPassword', { defaultValue: 'New password' })}
            <PasswordInput
              autoComplete="new-password"
              value={next}
              onChange={(event) => setNext(event.target.value)}
              disabled={busy}
              required
            />
          </label>
          <label className="grid gap-1 text-sm font-medium">
            {t('auth.confirmPassword', { defaultValue: 'Confirm new password' })}
            <PasswordInput
              autoComplete="new-password"
              value={confirm}
              onChange={(event) => setConfirm(event.target.value)}
              disabled={busy}
              required
            />
          </label>
          <p className="text-fg-muted text-xs">{t('invitation.passwordHint')}</p>
          {next && confirm && next !== confirm && (
            <p role="alert" className="text-sm">
              {t('auth.passwordMismatch', { defaultValue: 'Passwords do not match.' })}
            </p>
          )}
          <ProblemAlert problem={error} />
          {error?.status === 401 && error.code !== 'INVALID_CREDENTIALS' && (
            <Button type="button" variant="secondary" onClick={onLogout}>
              {t('auth.signInAgain', { defaultValue: 'Sign in again' })}
            </Button>
          )}
          <div className="flex flex-wrap gap-2">
            <Button
              type="submit"
              loading={busy}
              disabled={!current || Array.from(next).length < 12 || next !== confirm}
            >
              {t('auth.changePassword', { defaultValue: 'Change password' })}
            </Button>
            <Button type="button" variant="secondary" onClick={onLogout}>
              {t('auth.logout')}
            </Button>
          </div>
        </form>
      </Card>
    </main>
  );
}
