import { initI18n, localDayOffset, localToday } from '@kapsora/i18n';
import { render, screen } from '@testing-library/react';
import { beforeAll, describe, expect, it } from 'vitest';

import { settlementOverdue } from './overdue';
import { DueDate } from './SettlementDue';

beforeAll(() => {
  initI18n('tr');
});

describe('settlementOverdue', () => {
  it('marks an unpaid settlement whose due day has passed, by calendar day only', () => {
    const today = '2026-12-11';
    expect(settlementOverdue({ status: 'PARTIALLY_PAID', dueDate: '2026-12-01' }, today)).toBe(
      true,
    );
    expect(settlementOverdue({ status: 'APPROVED', dueDate: '2026-12-10' }, today)).toBe(true);
    expect(settlementOverdue({ status: 'POSTED', dueDate: '2026-12-10' }, today)).toBe(true);
    // Due today is not late yet; the dashboard counts due_date < today the same way.
    expect(settlementOverdue({ status: 'APPROVED', dueDate: today }, today)).toBe(false);
  });

  it('never marks a settlement that owes nothing or is not payable yet', () => {
    const today = '2026-12-11';
    for (const status of [
      'PAID',
      'RECONCILED',
      'CANCELLED',
      'DRAFT',
      'PENDING_APPROVAL',
    ] as const) {
      expect(settlementOverdue({ status, dueDate: '2026-11-01' }, today)).toBe(false);
    }
  });
});

describe('DueDate', () => {
  it('says "Vadesi geçti" beside a past due date on an open settlement', () => {
    render(<DueDate settlement={{ status: 'PARTIALLY_PAID', dueDate: localDayOffset(-10) }} />);
    const due = screen.getByTestId('settlement-due');
    expect(due).toHaveTextContent('Vadesi geçti');
    expect(due).toHaveClass('text-danger');
  });

  it('shows only the date when the settlement is paid or not yet due', () => {
    const { rerender } = render(
      <DueDate settlement={{ status: 'PAID', dueDate: localDayOffset(-10) }} withLabel />,
    );
    expect(screen.getByTestId('settlement-due')).not.toHaveTextContent('Vadesi geçti');
    expect(screen.getByTestId('settlement-due')).toHaveTextContent(/^Vade /);
    rerender(<DueDate settlement={{ status: 'APPROVED', dueDate: localToday() }} />);
    expect(screen.getByTestId('settlement-due')).not.toHaveTextContent('Vadesi geçti');
  });
});
