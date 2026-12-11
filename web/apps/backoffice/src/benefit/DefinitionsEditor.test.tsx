import { initI18n } from '@kapsora/i18n';
import { render, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { DefinitionsEditor } from './DefinitionsEditor';

it('clears hidden currency when changing a money definition to sessions', async () => {
  initI18n('en');
  const save = vi.fn().mockResolvedValue(undefined);
  render(
    <DefinitionsEditor
      definitions={[
        {
          id: 'definition-1',
          code: 'TEST_SESSIONS',
          name: 'Test sessions',
          unitType: 'MONEY',
          currencyCode: 'TRY',
          periodType: 'CALENDAR_YEAR',
          periodLength: 1,
          initialQuantity: '3',
          rolloverPolicy: 'NONE',
          rolloverCap: '',
          allowOverdraft: false,
          familyShared: false,
          status: 'ACTIVE',
        },
      ]}
      onSave={save}
      saving={false}
      problem={null}
    />,
  );
  const form = screen.getByTestId('definitions-form');
  const unit = form.querySelector('select[name="items.0.unitType"]');
  expect(unit).not.toBeNull();
  await userEvent.selectOptions(unit!, 'SESSION');
  await userEvent.click(within(form).getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(save.mock.calls[0]?.[0][0]).not.toHaveProperty('currencyCode');
});
