import { i18next, initI18n, type HelpApp } from '@kapsora/i18n';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { beforeAll, describe, expect, it } from 'vitest';

import { FormField } from './FormField';
import { Dialog } from './Dialog';
import {
  HelpButton,
  HelpDrawer,
  HelpHint,
  HelpTaskLauncher,
  PageHelpContent,
  matchHelpKey,
  pageHelpFor,
  taskForPath,
  useHelpTask,
  type HelpTask,
} from './Help';
import { Input } from './Input';

const testTask: HelpTask = {
  id: 'test-task',
  title: 'Adımlı görev',
  description: 'Bir sayfayı kullanma görevi.',
  routes: ['/requests/$requestId'],
  steps: [
    {
      id: 'first',
      title: 'İlk adım',
      body: 'Kontrolü inceleyin.',
      target: '#control',
      advance: { kind: 'observe' },
    },
  ],
};

describe('contextual guidance', () => {
  it('shows authored page guidance once in the on-demand drawer', () => {
    render(
      <HelpDrawer
        open
        onOpenChange={() => undefined}
        page={{
          title: 'Request',
          purpose: 'Review this request.',
          guideSteps: [{ label: 'Check', body: 'Read the status first.' }],
          tips: [{ label: 'Tip', body: 'Check the date.' }],
          cautions: [{ label: 'Caution', body: 'Verify before sending.' }],
          actions: [{ label: 'Open', body: 'Open a record to see its status.' }],
        }}
      />,
    );
    const drawer = screen.getByRole('dialog', { name: 'Request' });
    expect(within(drawer).getAllByText('Review this request.')).toHaveLength(1);
    expect(within(drawer).getByText('Read the status first.')).toBeInTheDocument();
    expect(within(drawer).getByText('Check the date.')).toBeInTheDocument();
    expect(within(drawer).getByText('Verify before sending.')).toBeInTheDocument();
    expect(within(drawer).getByText('Open a record to see its status.')).toBeInTheDocument();
    expect(screen.queryByTestId('page-guide')).toBeNull();
  });

  it('keeps an action repeated in the guide in its first-step position', () => {
    const repeated = { label: 'Open', body: 'Open a record.' };
    render(
      <PageHelpContent
        page={{
          title: 'Simple page',
          purpose: 'Review records.',
          guideSteps: [repeated],
          actions: [repeated],
          cautions: [{ label: 'Check', body: 'Check the status.' }],
        }}
      />,
    );
    expect(screen.getAllByText('Open a record.')).toHaveLength(1);
    expect(screen.getAllByRole('heading').map((heading) => heading.textContent)).toEqual([
      'Nasıl kullanılır',
      'Dikkat edilmesi gerekenler',
    ]);
    expect(screen.getByText('Check the status.')).toBeInTheDocument();
  });

  it('keeps the long reference focusable and the first step visible', async () => {
    const user = userEvent.setup();
    render(
      <PageHelpContent
        page={{
          title: 'Request',
          purpose: 'Review this request.',
          guideSteps: [{ label: 'Check', body: 'Read the status first.' }],
          statuses: Array.from({ length: 6 }, (_, index) => ({
            label: `Status ${index + 1}`,
            body: `Status explanation ${index + 1}.`,
          })),
        }}
      />,
    );
    const summary = screen.getByText('Durumlar');
    const disclosure = summary.closest('details');
    const definition = screen.getByText('Status explanation 1.');
    expect(screen.getAllByText('Durumlar')).toHaveLength(1);
    expect(screen.getByText('Read the status first.')).toBeVisible();
    expect(definition).not.toBeVisible();
    await user.tab();
    expect(summary).toHaveFocus();
    await user.click(summary);
    expect(disclosure).toHaveAttribute('open');
    expect(definition).toBeVisible();
    await user.click(summary);
    expect(definition).not.toBeVisible();
  });

  it('keeps a long reference visible when it is the only authored guidance', () => {
    render(
      <PageHelpContent
        page={{
          title: 'Request',
          purpose: 'Review this request.',
          sections: Array.from({ length: 6 }, (_, index) => ({
            label: `Section ${index + 1}`,
            body: `Section explanation ${index + 1}.`,
          })),
        }}
      />,
    );
    expect(screen.getByRole('heading', { name: 'Bölümler' })).toBeVisible();
    expect(screen.getByText('Section explanation 1.')).toBeVisible();
  });

  it('places page-specific guidance ahead of the general introduction and can replay it', async () => {
    const actions: string[] = [];
    render(
      <HelpDrawer
        open
        onOpenChange={(open) => actions.push(open ? 'open' : 'close')}
        onReplayOnboarding={() => actions.push('replay')}
        page={{
          title: 'Request',
          purpose: 'Review this request.',
          guideSteps: [{ label: 'Check', body: 'Read the status first.' }],
        }}
      >
        <HelpTaskLauncher tasks={[testTask]} onStart={() => undefined} />
      </HelpDrawer>,
    );
    const drawer = screen.getByRole('dialog', { name: 'Request' });
    const { getByText, getAllByRole, getByTestId } = within(drawer);
    const buttons = getAllByRole('button');
    const contextualTask = getByTestId('help-task-start-test-task');
    const guidance = getByText('Read the status first.');
    const replay = buttons.at(-1)!;
    expect(buttons[1]).toBe(contextualTask);
    expect(contextualTask.compareDocumentPosition(guidance)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(guidance.compareDocumentPosition(replay)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    await userEvent.click(replay);
    expect(actions).toEqual(['close', 'replay']);
  });

  it('offers only supplied tasks and matches the specific route', async () => {
    const started: string[] = [];
    render(<HelpTaskLauncher tasks={[testTask]} onStart={(id) => started.push(id)} />);
    expect(taskForPath('/requests/123', [testTask])?.id).toBe('test-task');
    expect(taskForPath('/requests', [testTask])).toBeUndefined();
    await userEvent.click(screen.getByTestId('help-task-start-test-task'));
    expect(started).toEqual(['test-task']);
  });

  it('keeps other permitted tasks behind a disclosure', async () => {
    const other = { ...testTask, id: 'other', title: 'Diğer görev' };
    render(
      <HelpTaskLauncher
        tasks={[testTask, other]}
        primaryTaskIds={[testTask.id]}
        onStart={() => undefined}
      />,
    );
    expect(screen.getByText('Diğer rehberler').closest('details')).not.toHaveAttribute('open');
    expect(screen.getByTestId('help-task-start-test-task')).toBeVisible();
    await userEvent.click(screen.getByText('Diğer rehberler'));
    expect(screen.getByTestId('help-task-start-other')).toBeVisible();
  });

  it('collapses every task when no task applies to the current page', async () => {
    render(<HelpTaskLauncher tasks={[testTask]} primaryTaskIds={[]} onStart={() => undefined} />);
    const disclosure = screen.getByText('Diğer rehberler').closest('details');
    expect(disclosure).not.toHaveAttribute('open');
    expect(screen.getByTestId('help-task-start-test-task').closest('details')).toBe(disclosure);
    await userEvent.click(screen.getByText('Diğer rehberler'));
    expect(disclosure).toHaveAttribute('open');
  });

  it('retains chosen steps across route renders and clears them after a scope change', async () => {
    function Harness({ scope, tasks }: { scope: string; tasks: HelpTask[] }) {
      const task = useHelpTask(scope, tasks);
      return (
        <>
          <button onClick={() => task.start('test-task')}>Start</button>
          <span data-testid="active-step">{task.active?.steps[0]?.title ?? 'none'}</span>
        </>
      );
    }
    const { rerender } = render(<Harness scope="tenant-a" tasks={[testTask]} />);
    await userEvent.click(screen.getByText('Start'));
    expect(screen.getByTestId('active-step')).toHaveTextContent('İlk adım');
    rerender(<Harness scope="tenant-a" tasks={[{ ...testTask, steps: [] }]} />);
    expect(screen.getByTestId('active-step')).toHaveTextContent('İlk adım');
    rerender(<Harness scope="tenant-b" tasks={[testTask]} />);
    expect(screen.getByTestId('active-step')).toHaveTextContent('none');
    rerender(<Harness scope="tenant-a" tasks={[testTask]} />);
    expect(screen.getByTestId('active-step')).toHaveTextContent('none');
    await userEvent.click(screen.getByText('Start'));
    rerender(<Harness scope="tenant-a" tasks={[]} />);
    expect(screen.getByTestId('active-step')).toHaveTextContent('none');
    rerender(<Harness scope="tenant-a" tasks={[testTask]} />);
    expect(screen.getByTestId('active-step')).toHaveTextContent('none');
  });
});

beforeAll(() => {
  initI18n('tr');
  i18next.addResourceBundle(
    'tr',
    'help',
    {
      terms: {
        mahsup: {
          title: 'Mahsup',
          body: 'Ödenecek tutardan düşülen, daha önce fazla ödenmiş para.',
        },
      },
      // A page of its own, so the real content the apps ship cannot merge into it.
      pages: {
        backoffice: {
          testPage: {
            title: 'Deneme sayfası',
            purpose: 'Bekleyen işler, hangisi sizde, hangisi gecikti.',
            sections: [{ label: 'Bende', body: 'Üstlendiğiniz işler.' }],
            statuses: [{ label: 'Gecikti', body: 'Termini geçmiş iş.' }],
          },
        },
      },
    },
    true,
    true,
  );
});

describe('the help mark', () => {
  it('opens on press with the term explained, and closes on Escape', async () => {
    render(<HelpHint term="mahsup" />);
    const mark = screen.getByRole('button', { name: 'Yardım: Mahsup' });
    await userEvent.click(mark);
    const popover = await screen.findByRole('dialog');
    expect(within(popover).getByText('Mahsup')).toBeInTheDocument();
    expect(within(popover).getByText(/fazla ödenmiş para/)).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('opens from the keyboard with the explanation written in place', async () => {
    render(<HelpHint title="Onaylanan" body="Sunucunun karar verdiği tutar." />);
    await userEvent.tab();
    expect(screen.getByRole('button', { name: 'Yardım: Onaylanan' })).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    expect(await screen.findByRole('dialog')).toHaveTextContent('Sunucunun karar verdiği tutar.');
  });

  it('opens for a mouse hover and not for a finger, and a hover never moves focus', async () => {
    render(
      <>
        <input aria-label="Not" />
        <HelpHint title="Vade" body="Ödemenin son günü." />
      </>,
    );
    const input = screen.getByRole('textbox', { name: 'Not' });
    input.focus();
    const mark = screen.getByRole('button', { name: 'Yardım: Vade' });

    const pointer = (type: string, pointerType: string) =>
      new window.PointerEvent(type, { pointerType, bubbles: true, cancelable: true });

    fireEvent(mark, pointer('pointerover', 'touch'));
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(screen.queryByRole('dialog')).toBeNull();

    fireEvent(mark, pointer('pointerover', 'mouse'));
    const hint = await screen.findByRole('dialog', { name: 'Vade' });
    expect(hint).toHaveTextContent('Ödemenin son günü.');
    expect(input).toHaveFocus();
    fireEvent(mark, pointer('pointerout', 'mouse'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    // Closing what a hover opened leaves the person where they were typing.
    expect(input).toHaveFocus();
  });

  it('pins open on a press after a hover, and a second press closes it', async () => {
    render(<HelpHint title="Vade" body="Ödemenin son günü." />);
    const mark = screen.getByRole('button', { name: 'Yardım: Vade' });
    const pointer = (type: string, pointerType: string) =>
      new window.PointerEvent(type, { pointerType, bubbles: true, cancelable: true });

    fireEvent(mark, pointer('pointerover', 'mouse'));
    await screen.findByRole('dialog');
    await userEvent.click(mark);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    // Pinned: the pointer leaving no longer closes it.
    fireEvent(mark, pointer('pointerout', 'mouse'));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    await userEvent.click(mark);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('does not return focus to a previously pressed hint after a later hover closes', async () => {
    render(
      <>
        <input aria-label="Current field" />
        <HelpHint title="Vade" body="Ödemenin son günü." />
      </>,
    );
    const mark = screen.getByRole('button', { name: 'Yardım: Vade' });
    const input = screen.getByRole('textbox', { name: 'Current field' });
    await userEvent.click(mark);
    await screen.findByRole('dialog');
    await userEvent.click(mark);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    input.focus();
    const pointer = (type: string) =>
      new window.PointerEvent(type, { pointerType: 'mouse', bubbles: true, cancelable: true });
    fireEvent(mark, pointer('pointerover'));
    await screen.findByRole('dialog');
    fireEvent(mark, pointer('pointerout'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(input).toHaveFocus();
  });

  it('renders nothing for a term nobody has written', () => {
    const { container } = render(<HelpHint term="yok" />);
    expect(container).toBeEmptyDOMElement();
  });
});

describe('a field with help', () => {
  it('keeps the mark beside the label, never inside it', async () => {
    render(
      <FormField label="Mahsup" help={<HelpHint term="mahsup" />}>
        <Input name="offset" />
      </FormField>,
    );
    const input = screen.getByLabelText('Mahsup');
    expect(input).toHaveAttribute('name', 'offset');
    const mark = screen.getByRole('button', { name: 'Yardım: Mahsup' });
    expect(mark.closest('label')).toBeNull();
    await userEvent.click(mark);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });
});

describe('the page help', () => {
  function ControlledHelp({
    removable = false,
    handoff = false,
  }: {
    removable?: boolean;
    handoff?: boolean;
  }) {
    const [open, setOpen] = useState(false);
    const [showTrigger, setShowTrigger] = useState(true);
    const [nextOpen, setNextOpen] = useState(false);
    return (
      <>
        {showTrigger ? (
          <HelpButton label="Yardım" expanded={open} onClick={() => setOpen(true)} />
        ) : null}
        <HelpDrawer
          open={open}
          onOpenChange={setOpen}
          page={{ title: 'Sayfa yardımı', purpose: 'Bu sayfanın açıklaması.' }}
        >
          {removable ? (
            <button type="button" onClick={() => setShowTrigger(false)}>
              Tetikleyiciyi kaldır
            </button>
          ) : null}
          {handoff ? (
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                setNextOpen(true);
              }}
            >
              Sonraki göreve geç
            </button>
          ) : null}
        </HelpDrawer>
        {handoff ? (
          <Dialog open={nextOpen} onOpenChange={setNextOpen} title="Sonraki görev">
            <button type="button">Yeni görev düğmesi</button>
          </Dialog>
        ) : null}
      </>
    );
  }

  it('returns focus to the external Help button after Escape', async () => {
    const user = userEvent.setup();
    render(<ControlledHelp />);
    const opener = screen.getByRole('button', { name: 'Yardım' });
    await user.click(opener);
    expect(await screen.findByRole('dialog', { name: 'Sayfa yardımı' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(opener).toHaveFocus();
  });

  it('returns focus after the close button and tolerates a removed opener', async () => {
    const user = userEvent.setup();
    render(<ControlledHelp removable />);
    const opener = screen.getByRole('button', { name: 'Yardım' });
    await user.click(opener);
    await user.click(screen.getByRole('button', { name: 'Kapat' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(opener).toHaveFocus();

    await user.click(opener);
    await user.click(screen.getByRole('button', { name: 'Tetikleyiciyi kaldır' }));
    expect(screen.queryByRole('button', { name: 'Yardım' })).toBeNull();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).not.toBe(opener);
  });

  it('does not override focus given to another destination while closing', async () => {
    const user = userEvent.setup();
    render(<ControlledHelp handoff />);
    const opener = screen.getByRole('button', { name: 'Yardım' });
    await user.click(opener);
    await user.click(screen.getByRole('button', { name: 'Sonraki göreve geç' }));
    expect(await screen.findByRole('dialog', { name: 'Sonraki görev' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Yeni görev düğmesi' })).toHaveFocus();
    expect(opener).not.toHaveFocus();
  });

  it('matches the most specific route and falls back to the app', () => {
    const routes = {
      '/': 'home',
      '/claims': 'claims',
      '/claims/new': 'claimNew',
      '/claims/$claimId': 'claim',
      '/organizations/$organizationId/edit': 'organizationEdit',
    };
    expect(matchHelpKey('/', routes)).toBe('home');
    expect(matchHelpKey('/claims', routes)).toBe('claims');
    expect(matchHelpKey('/claims/new', routes)).toBe('claimNew');
    expect(matchHelpKey('/claims/01J', routes)).toBe('claim');
    expect(matchHelpKey('/claims/01J/', routes)).toBe('claim');
    expect(matchHelpKey('/organizations/9/edit', routes)).toBe('organizationEdit');
    expect(matchHelpKey('/organizations/9', routes)).toBeUndefined();

    const fallback = { title: 'Yardım', purpose: 'Henüz yazılmadı.' };
    expect(pageHelpFor('backoffice', '/test', { '/test': 'testPage' }, fallback).title).toBe(
      'Deneme sayfası',
    );
    // A route with no page of its own gets the app's help, which every app ships.
    expect(pageHelpFor('backoffice', '/nowhere', {}, fallback).title).toBe('Yönetim paneli');
    expect(pageHelpFor('member', '/nowhere', {}, fallback).title).toBe('Üye uygulaması');
    // An app nothing is written for gets the fallback the shell handed in.
    expect(pageHelpFor('nowhere' as HelpApp, '/nowhere', {}, fallback)).toBe(fallback);
  });

  it('shows the page in a drawer: purpose, sections and statuses in order', () => {
    const page = pageHelpFor(
      'backoffice',
      '/test',
      { '/test': 'testPage' },
      {
        title: '',
        purpose: '',
      },
    );
    render(<HelpDrawer open onOpenChange={() => {}} page={page} />);
    const drawer = screen.getByRole('dialog', { name: 'Deneme sayfası' });
    expect(within(drawer).getByText(/hangisi gecikti/)).toBeInTheDocument();
    const headings = within(drawer)
      .getAllByRole('heading', { level: 3 })
      .map((heading) => heading.textContent);
    expect(headings).toEqual(['Bölümler', 'Durumlar']);
    expect(within(drawer).getAllByRole('term')[0]).toHaveTextContent('Bende');
    expect(within(drawer).getByRole('button', { name: 'Kapat' })).toBeInTheDocument();
  });
});
