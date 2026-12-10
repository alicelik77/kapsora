import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { PasswordChangeForm } from './PasswordChangeForm';

describe('PasswordChangeForm', () => {
  it('requires matching new passwords and sends the current password only to the command', async () => {
    const change = vi.fn().mockResolvedValue(undefined);
    render(<PasswordChangeForm forced onChange={change} onLogout={vi.fn()} />);
    const current = screen.getByLabelText(/Current password/i);
    const next = screen.getByLabelText(/^New password$/i);
    const confirm = screen.getByLabelText(/Confirm new password/i);
    fireEvent.change(current, { target: { value: 'old password 2026' } });
    fireEvent.change(next, { target: { value: 'new password 2026' } });
    fireEvent.change(confirm, { target: { value: 'different password 2026' } });
    expect(screen.getByRole('button', { name: /Change password/i })).toBeDisabled();
    fireEvent.change(confirm, { target: { value: 'new password 2026' } });
    fireEvent.click(screen.getByRole('button', { name: /Change password/i }));
    await waitFor(() =>
      expect(change).toHaveBeenCalledWith('old password 2026', 'new password 2026'),
    );
  });
});
