import { renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { selectDemoAccount } from './demoSelection';
import { useDemoAvailability } from './useDemoAvailability';

afterEach(() => vi.unstubAllGlobals());

describe('useDemoAvailability', () => {
  it('enables local development with the existing direct sign-in mode', () => {
    const { result } = renderHook(() => useDemoAvailability(true));
    expect(result.current).toEqual({ enabled: true, loginMode: 'direct' });
  });

  it('uses runtime enabled/password capability in production', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({ enabled: true, loginMode: 'password' }),
      }),
    );
    const { result } = renderHook(() => useDemoAvailability(false));
    await waitFor(() => expect(result.current).toEqual({ enabled: true, loginMode: 'password' }));
  });

  it('keeps ordinary sign-in when the runtime endpoint is disabled or unavailable', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({ enabled: false, loginMode: 'password' }),
      }),
    );
    const disabled = renderHook(() => useDemoAvailability(false));
    await waitFor(() => expect(disabled.result.current.enabled).toBe(false));
    disabled.unmount();

    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    const unavailable = renderHook(() => useDemoAvailability(false));
    await waitFor(() => expect(unavailable.result.current.enabled).toBe(false));
  });
});

describe('selectDemoAccount', () => {
  it('fills the username and focuses password without attempting a known-password sign-in', () => {
    const setUsername = vi.fn();
    const clearPassword = vi.fn();
    const signInDirectly = vi.fn();
    const focusPassword = vi.fn();

    selectDemoAccount({
      username: 'member.a',
      isDevelopment: false,
      loginMode: 'password',
      setUsername,
      clearPassword,
      signInDirectly,
      focusPassword,
    });

    expect(setUsername).toHaveBeenCalledWith('member.a');
    expect(clearPassword).toHaveBeenCalledOnce();
    expect(focusPassword).toHaveBeenCalledOnce();
    expect(signInDirectly).not.toHaveBeenCalled();
  });
});
