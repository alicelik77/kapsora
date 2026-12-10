import type { DemoLoginMode } from './useDemoAvailability';

export function selectDemoAccount({
  username,
  isDevelopment,
  loginMode,
  setUsername,
  clearPassword,
  signInDirectly,
  focusPassword,
}: {
  username: string;
  isDevelopment: boolean;
  loginMode: DemoLoginMode;
  setUsername: (username: string) => void;
  clearPassword: () => void;
  signInDirectly: (username: string) => void;
  focusPassword: () => void;
}): void {
  setUsername(username);
  clearPassword();
  if (isDevelopment && loginMode === 'direct') signInDirectly(username);
  else focusPassword();
}
