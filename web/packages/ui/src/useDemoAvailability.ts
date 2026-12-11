import { useEffect, useState } from 'react';

export type DemoLoginMode = 'password' | 'direct';

export interface DemoAvailability {
  enabled: boolean;
  loginMode: DemoLoginMode;
}

const DISABLED: DemoAvailability = { enabled: false, loginMode: 'password' };

/** Reads the same-origin deployment's public demo capability. Failure safely hides the chooser. */
export function useDemoAvailability(isDevelopment: boolean): DemoAvailability {
  const [availability, setAvailability] = useState<DemoAvailability>(
    isDevelopment ? { enabled: true, loginMode: 'direct' } : DISABLED,
  );

  useEffect(() => {
    if (isDevelopment) return;
    let active = true;
    void fetch('/api/v1/demo', { credentials: 'same-origin' })
      .then((response) => (response.ok ? response.json() : null))
      .then((body: unknown) => {
        if (!active) return;
        if (
          body &&
          typeof body === 'object' &&
          'enabled' in body &&
          body.enabled === true &&
          'loginMode' in body &&
          (body.loginMode === 'password' || body.loginMode === 'direct')
        ) {
          setAvailability({ enabled: true, loginMode: body.loginMode });
        } else {
          setAvailability(DISABLED);
        }
      })
      .catch(() => {
        if (active) setAvailability(DISABLED);
      });
    return () => {
      active = false;
    };
  }, [isDevelopment]);

  return availability;
}
