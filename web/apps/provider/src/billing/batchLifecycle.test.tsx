// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { ApiError } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

function draftBatch() {
  return api.world.batches.find((row) => row.status === 'DRAFT')!;
}

function freeCandidate(batch: ReturnType<typeof draftBatch>) {
  const held = new Set(api.world.batchInvoices.map((row) => row.invoiceId));
  const candidate = api.world.invoices.find(
    (row) =>
      row.status === 'SUBMITTED' &&
      row.providerOrganizationId === batch.providerOrganizationId &&
      (row.payerOrganizationId ?? null) === (batch.payerOrganizationId ?? null) &&
      row.domainCode === batch.domainCode &&
      row.currencyCode === batch.currencyCode &&
      !held.has(row.id),
  );
  expect(candidate).toBeDefined();
  return candidate!;
}

async function open(batchId: string) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/billing/batches/${batchId}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('membership-list');
  const tenantId = services.store.getState().activeTenant!.tenant.id;
  return { services, history, user, tenantId };
}

async function pick(invoiceNumber: string, user: ReturnType<typeof userEvent.setup>) {
  const checkbox = await within(screen.getByTestId('membership-list')).findByLabelText(
    new RegExp(invoiceNumber),
  );
  await user.click(checkbox);
  expect(checkbox).toBeChecked();
  return checkbox;
}

describe('draft batch edit lifecycle', () => {
  it.each([
    { count: 2, min: 1, max: 7 },
    { count: 81, min: 50, max: 100 },
  ])(
    'shows the server-provided count limits ($min–$max) after submit refusal',
    async ({ count, min, max }) => {
      const draft = draftBatch();
      const { services, user } = await open(draft.id);
      vi.spyOn(services.ops.billing, 'submitBatch').mockRejectedValue(
        new ApiError({
          type: 'about:blank',
          title: 'Count outside institution limit',
          status: 422,
          code: 'BATCH_SIZE_OUT_OF_RANGE',
          traceId: '',
          extensions: { invoiceCount: count, minInvoices: min, maxInvoices: max },
        }),
      );
      await user.click(screen.getByTestId('batch-submit'));
      const guidance = await screen.findByTestId('batch-count-guidance');
      expect(guidance).toHaveTextContent(`Bu icmalde ${count} fatura var.`);
      expect(guidance).toHaveTextContent(`${min}–${max} fatura`);
    },
  );

  it('keeps the server problem without inventing count limits when extensions are malformed', async () => {
    const draft = draftBatch();
    const { services, user } = await open(draft.id);
    vi.spyOn(services.ops.billing, 'submitBatch').mockRejectedValue(
      new ApiError({
        type: 'about:blank',
        title: 'Count outside institution limit',
        status: 422,
        code: 'BATCH_SIZE_OUT_OF_RANGE',
        traceId: '',
        extensions: { invoiceCount: 2, minInvoices: '50', maxInvoices: 100 },
      }),
    );
    await user.click(screen.getByTestId('batch-submit'));
    await waitFor(() =>
      expect(
        document.querySelector('[data-problem-code="BATCH_SIZE_OUT_OF_RANGE"]'),
      ).toBeInTheDocument(),
    );
    expect(screen.queryByTestId('batch-count-guidance')).toBeNull();
  });

  it('does not submit unsaved membership', async () => {
    const draft = draftBatch();
    const candidate = freeCandidate(draft);
    const { services, user } = await open(draft.id);
    const submit = vi.spyOn(services.ops.billing, 'submitBatch');
    await pick(candidate.invoiceNumber, user);
    fireEvent.click(screen.getByTestId('batch-submit'));
    expect(submit).not.toHaveBeenCalled();
    expect(api.world.batches.find((row) => row.id === draft.id)?.status).toBe('DRAFT');
  });

  it('freezes all membership IDs and locks editing and submit during a pending save', async () => {
    const draft = draftBatch();
    const candidate = freeCandidate(draft);
    const originalIds = api.world.batchInvoices
      .filter((row) => row.batchId === draft.id)
      .map((row) => row.invoiceId);
    const { services, user } = await open(draft.id);
    const checkbox = await pick(candidate.invoiceNumber, user);
    const originalPut = services.ops.billing.putBatchInvoices.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const put = vi
      .spyOn(services.ops.billing, 'putBatchInvoices')
      .mockImplementation(async (...args) => {
        await gate;
        return originalPut(...args);
      });
    const submit = vi.spyOn(services.ops.billing, 'submitBatch');
    const saveButton = screen.getByRole('button', { name: 'Faturaları kaydet' });
    act(() => {
      fireEvent.click(saveButton);
      fireEvent.click(saveButton);
      fireEvent.click(screen.getByTestId('batch-submit'));
    });
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect(put.mock.calls[0]![3].invoiceIds).toEqual([...originalIds, candidate.id]);
    expect(checkbox).toBeDisabled();
    expect(screen.getByTestId('batch-submit')).toBeDisabled();
    fireEvent.click(screen.getByTestId('batch-submit'));
    fireEvent.click(saveButton);
    expect(put).toHaveBeenCalledTimes(1);
    expect(submit).not.toHaveBeenCalled();
    await act(async () => release());
    await waitFor(() => expect(checkbox).toBeEnabled());
  });

  it('holds dirty IDs after a remote batch version change until explicit discard', async () => {
    const draft = draftBatch();
    const candidate = freeCandidate(draft);
    const { services, user, tenantId } = await open(draft.id);
    const checkbox = await pick(candidate.invoiceNumber, user);
    draft.rowVersion += 1;
    await act(async () => {
      await services.queryClient.refetchQueries({
        queryKey: ['provider', tenantId, 'billing', 'batch', draft.id],
      });
    });
    await screen.findByTestId('batch-version-conflict');
    expect(checkbox).toBeChecked();
    expect(screen.getByTestId('batch-submit')).toBeDisabled();
    const put = vi.spyOn(services.ops.billing, 'putBatchInvoices');
    fireEvent.click(screen.getByRole('button', { name: 'Faturaları kaydet' }));
    expect(put).not.toHaveBeenCalled();
    await user.click(screen.getByTestId('batch-discard-changes'));
    await waitFor(() => expect(checkbox).not.toBeChecked());
  });

  it('does not replay step-up submit after the batch version changes', async () => {
    const draft = draftBatch();
    const { services, user, tenantId } = await open(draft.id);
    const originalSubmit = services.ops.billing.submitBatch.bind(services.ops.billing);
    let calls = 0;
    const submit = vi
      .spyOn(services.ops.billing, 'submitBatch')
      .mockImplementation(async (...args) => {
        calls += 1;
        if (calls === 1) {
          throw new ApiError({
            type: 'about:blank',
            title: 'Password required',
            status: 403,
            code: 'STEP_UP_REQUIRED',
            traceId: '',
          });
        }
        return originalSubmit(...args);
      });
    await user.click(screen.getByTestId('batch-submit'));
    await screen.findByRole('dialog');
    draft.rowVersion += 1;
    await act(async () => {
      await services.queryClient.refetchQueries({
        queryKey: ['provider', tenantId, 'billing', 'batch', draft.id],
      });
    });
    const dialog = screen.queryByRole('dialog');
    if (dialog) {
      await user.type(within(dialog).getByLabelText(/^Parola/), PASSWORD);
      fireEvent.submit(dialog.querySelector('form')!);
    }
    await waitFor(() => expect(submit).toHaveBeenCalledTimes(1));
    expect(api.world.batches.find((row) => row.id === draft.id)?.status).toBe('DRAFT');
  });

  it('abandons a pending step-up submit when the operator leaves the batch', async () => {
    const draft = draftBatch();
    const { services, history, user } = await open(draft.id);
    const submit = vi.spyOn(services.ops.billing, 'submitBatch').mockRejectedValue(
      new ApiError({
        type: 'about:blank',
        title: 'Password required',
        status: 403,
        code: 'STEP_UP_REQUIRED',
        traceId: '',
      }),
    );
    await user.click(screen.getByTestId('batch-submit'));
    await screen.findByRole('dialog');
    expect(submit).toHaveBeenCalledTimes(1);
    await act(async () => history.push('/billing/batches'));
    await act(async () => services.store.stepUp(PASSWORD));
    expect(submit).toHaveBeenCalledTimes(1);
    expect(api.world.batches.find((row) => row.id === draft.id)?.status).toBe('DRAFT');
  });

  it('does not replay submit when its grant disappears during password confirmation', async () => {
    const draft = draftBatch();
    const { services, user } = await open(draft.id);
    const submit = vi.spyOn(services.ops.billing, 'submitBatch').mockImplementation(async () => {
      throw new ApiError({
        type: 'about:blank',
        title: 'Password required',
        status: 403,
        code: 'STEP_UP_REQUIRED',
        traceId: '',
      });
    });
    await user.click(screen.getByTestId('batch-submit'));
    const dialog = await screen.findByRole('dialog');
    expect(submit).toHaveBeenCalledTimes(1);
    const originalStepUp = services.ops.session.stepUp.bind(services.ops.session);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const confirm = vi.spyOn(services.ops.session, 'stepUp').mockImplementation(async (...args) => {
      await gate;
      return originalStepUp(...args);
    });
    await user.type(within(dialog).getByLabelText(/^Parola/), PASSWORD);
    fireEvent.submit(dialog.querySelector('form')!);
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    const tenant = services.store.getState().activeTenant!;
    act(() =>
      services.store.setState({
        activeTenant: {
          ...tenant,
          permissions: tenant.permissions.filter((permission) => permission !== 'batch.submit'),
        },
      }),
    );
    await act(async () => release());
    expect(submit).toHaveBeenCalledTimes(1);
    expect(api.world.batches.find((row) => row.id === draft.id)?.status).toBe('DRAFT');
  });

  it('keeps batch B step-up open when batch A password confirmation finishes late', async () => {
    const first = draftBatch();
    const second = {
      ...first,
      id: api.world.nextId(),
      reference: 'ROUTE-RACE-B',
      rowVersion: 1,
    };
    api.world.batches.push(second);
    api.world.batchInvoices.push(
      ...api.world.batchInvoices
        .filter((row) => row.batchId === first.id)
        .map((row) => ({ ...row, id: api.world.nextId(), batchId: second.id })),
    );
    const { services, history, user } = await open(first.id);
    const submit = vi.spyOn(services.ops.billing, 'submitBatch').mockRejectedValue(
      new ApiError({
        type: 'about:blank',
        title: 'Password required',
        status: 403,
        code: 'STEP_UP_REQUIRED',
        traceId: '',
      }),
    );
    const originalStepUp = services.ops.session.stepUp.bind(services.ops.session);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const confirm = vi.spyOn(services.ops.session, 'stepUp').mockImplementation(async (...args) => {
      await gate;
      return originalStepUp(...args);
    });

    await user.click(screen.getByTestId('batch-submit'));
    const firstDialog = await screen.findByRole('dialog');
    await user.type(within(firstDialog).getByLabelText(/^Parola/), PASSWORD);
    fireEvent.submit(firstDialog.querySelector('form')!);
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));

    await act(async () => history.push(`/billing/batches/${second.id}`));
    await screen.findByText('ROUTE-RACE-B');
    await user.click(screen.getByTestId('batch-submit'));
    expect(submit).toHaveBeenCalledTimes(2);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();

    await act(async () => release());
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Vazgeç' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByTestId('batch-submit')).toBeEnabled();
    expect(submit).toHaveBeenCalledTimes(2);
  });
});
