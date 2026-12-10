import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppShell } from './PageShell';

afterEach(() => vi.unstubAllGlobals());

describe('AppShell mobile drawer', () => {
  it('closes and releases the scroll lock when the viewport becomes desktop sized', async () => {
    let desktop = false;
    const listeners = new Set<() => void>();
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        get matches() {
          return desktop;
        },
        addEventListener: (_type: string, callback: () => void) => listeners.add(callback),
        removeEventListener: (_type: string, callback: () => void) => listeners.delete(callback),
      })),
    );

    render(
      <AppShell header={<span>Header</span>} nav={<nav>Navigation</nav>} menuLabel="Menu">
        Content
      </AppShell>,
    );

    await userEvent.click(screen.getByRole('button', { name: 'Menu' }));
    expect(screen.getByRole('dialog', { name: 'Menu' })).toBeInTheDocument();
    expect(document.body.style.overflow).toBe('hidden');

    act(() => {
      desktop = true;
      listeners.forEach((listener) => listener());
    });

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(document.body.style.overflow).toBe('');
    expect(screen.getByRole('button', { name: 'Menu' })).toHaveAttribute('aria-expanded', 'false');
  });
});
