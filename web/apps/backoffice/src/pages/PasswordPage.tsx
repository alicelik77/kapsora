import { useSession, useSessionStore } from '@kapsora/auth';
import { PasswordChangeForm } from '@kapsora/ui';
import { useNavigate } from '@tanstack/react-router';

export function PasswordPage() {
  const store = useSessionStore();
  const forced = useSession((state) => state.session?.mustChangePassword === true);
  const navigate = useNavigate();
  return (
    <PasswordChangeForm
      forced={forced}
      onChange={async (current, next) => {
        await store.changePassword(current, next);
        await navigate({ to: '/' });
      }}
      onLogout={() => void store.logout().finally(() => navigate({ to: '/auth/logout' }))}
    />
  );
}
