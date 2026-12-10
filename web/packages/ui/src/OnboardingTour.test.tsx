import { initI18n } from '@kapsora/i18n';
import { StrictMode, type ReactNode } from 'react';
import { act, render, renderHook, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { GuidedTour, useOnboardingTour, type TourScope, type TourStep } from './OnboardingTour';

beforeAll(() => initI18n('tr'));

const scope = (userId: string, tenantId = 'tenant'): TourScope => ({
  userId,
  tenantId,
  app: 'member',
  version: 'test-1',
});

const clickSteps: TourStep[] = [
  {
    id: 'open',
    title: 'Menüyü aç',
    body: 'Gerçek düğmeye basın.',
    target: '[data-tour="open"]',
    advance: { kind: 'click' },
  },
  {
    id: 'check',
    title: 'Sonucu kontrol et',
    body: 'Listeyi inceleyin.',
    target: '[data-tour="result"]',
    advance: { kind: 'observe' },
  },
];

describe('GuidedTour spotlight', () => {
  it('advances past navigation when the destination is already visible', async () => {
    const onFinish = vi.fn();
    const navigation: TourStep = {
      ...clickSteps[0]!,
      advance: { kind: 'navigate' },
      completionTarget: '[data-tour="result"]',
    };
    render(
      <>
        <div data-tour="result">Result</div>
        <GuidedTour
          open
          steps={[navigation, clickSteps[1]!]}
          onSkip={vi.fn()}
          onFinish={onFinish}
        />
      </>,
    );
    await waitFor(() =>
      expect(screen.getByTestId('onboarding-tour')).toHaveAttribute('data-step-id', 'check'),
    );
    expect(onFinish).not.toHaveBeenCalled();
  });

  it('advances only on an actual target click, then observes a visible marker', async () => {
    const onFinish = vi.fn();
    render(
      <>
        <button data-tour="open">Open</button>
        <div data-tour="result">Result</div>
        <GuidedTour open steps={clickSteps} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    expect(screen.getByTestId('tour-spotlight')).toHaveAttribute(
      'data-tour-target',
      '[data-tour="open"]',
    );
    expect(screen.getByTestId('onboarding-tour')).toHaveAttribute('data-step-id', 'open');
    expect(screen.queryByRole('button', { name: 'İleri' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Open' }));
    await waitFor(() =>
      expect(screen.getByTestId('onboarding-tour')).toHaveAttribute('data-step-id', 'check'),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Turu tamamla' }));
    expect(onFinish).toHaveBeenCalledOnce();
  });

  it('waits for a mutation success marker after the click', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'save',
      title: 'Kaydet',
      body: 'Kaydedin.',
      target: '[data-tour="save"]',
      advance: { kind: 'click' },
      completionTarget: '[data-tour="saved"]',
    };
    const { rerender } = render(
      <>
        <button data-tour="save">Save</button>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    expect(onFinish).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onFinish).not.toHaveBeenCalled();
    rerender(
      <>
        <span data-tour="saved">Saved</span>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    await waitFor(() => expect(onFinish).toHaveBeenCalledOnce());
  });

  it('does not accept a stale success marker from before a failed mutation', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'save',
      title: 'Kaydet',
      body: 'Kaydedin.',
      target: '[data-tour="save"]',
      advance: { kind: 'click' },
      completionTarget: '[data-tour="saved"]',
    };
    render(
      <>
        <button data-tour="save">Save</button>
        <span data-tour="saved">Previous save</span>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(screen.getByText('İşlemin sonucunu bekliyorum…')).toBeInTheDocument(),
    );
    expect(onFinish).not.toHaveBeenCalled();
  });

  it('does not accept an unchanged status marker remounted after a failed command', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'publish',
      title: 'Publish',
      body: 'Publish the contract.',
      target: '[data-tour="publish"]',
      advance: { kind: 'click' },
      completionTarget: '[data-tour="status"]',
    };
    const view = (key: string, status: string) => (
      <>
        <button data-tour="publish">Publish</button>
        <span key={key} data-tour="status">
          {status}
        </span>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>
    );
    const { rerender } = render(view('old', 'Draft'));
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }));
    rerender(view('new', 'Draft'));
    await waitFor(() =>
      expect(screen.getByText('İşlemin sonucunu bekliyorum…')).toBeInTheDocument(),
    );
    expect(onFinish).not.toHaveBeenCalled();
    rerender(view('newer', 'Published'));
    await waitFor(() => expect(onFinish).toHaveBeenCalledOnce());
  });

  it('suspends the coach while an unrelated modal owns focus and resumes afterward', async () => {
    const step: TourStep = {
      id: 'publish',
      title: 'Publish',
      body: 'Publish the contract.',
      target: '[data-tour="publish"]',
      advance: { kind: 'click' },
      completionTarget: '[data-tour="status"]',
    };
    const onFinish = vi.fn();
    const view = (modal: boolean) => (
      <>
        <button data-tour="publish">Publish</button>
        <span data-tour="status">Draft</span>
        {modal ? (
          <div role="dialog" aria-modal="true" aria-label="Password confirmation">
            <input aria-label="Password" />
          </div>
        ) : null}
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>
    );
    const { rerender } = render(view(false));
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }));
    rerender(view(true));
    await waitFor(() => expect(screen.queryByTestId('onboarding-tour')).toBeNull());
    expect(onFinish).not.toHaveBeenCalled();
    rerender(view(false));
    await waitFor(() =>
      expect(screen.getByTestId('onboarding-tour')).toHaveAttribute('data-step-id', 'publish'),
    );
    expect(onFinish).not.toHaveBeenCalled();
  });

  it('recognizes a completion attribute added to an existing form', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'search',
      title: 'Ara',
      body: 'Arayın.',
      target: '[data-tour="search"]',
      advance: { kind: 'click' },
      completionTarget: '[data-tour="search-loaded"]',
    };
    const { rerender } = render(
      <>
        <form>
          <button type="button" data-tour="search">
            Search
          </button>
        </form>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Search' }));
    expect(onFinish).not.toHaveBeenCalled();
    rerender(
      <>
        <form data-tour="search-loaded">
          <button type="button" data-tour="search">
            Search
          </button>
        </form>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    await waitFor(() => expect(onFinish).toHaveBeenCalledOnce());
  });

  it('keeps an observation anchored to status until its completion marker is visible', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'scan',
      title: 'Tarama',
      body: 'Durumu izleyin.',
      target: '[data-tour="receipt-scan"]',
      advance: { kind: 'observe' },
      completionTarget: '[data-tour="receipt-clean"]',
    };
    const { rerender } = render(
      <>
        <div data-tour="receipt-scan">Pending</div>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    expect(screen.getByTestId('tour-spotlight')).toHaveAttribute(
      'data-tour-target',
      '[data-tour="receipt-scan"]',
    );
    expect(screen.queryByRole('button', { name: 'Turu tamamla' })).not.toBeInTheDocument();
    expect(
      screen.queryByText('Bu kontrol henüz görünmüyor. Ekranı açıp tekrar deneyin.'),
    ).not.toBeInTheDocument();
    rerender(
      <>
        <div data-tour="receipt-scan">Pending</div>
        <div data-tour="receipt-clean">Clean</div>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    await waitFor(() => expect(screen.getByRole('button', { name: 'Turu tamamla' })).toBeEnabled());
    expect(onFinish).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Turu tamamla' }));
    expect(onFinish).toHaveBeenCalledOnce();
  });

  it('requires a meaningful user edit before continuing', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'name',
      title: 'Ad',
      body: 'Ad girin.',
      target: '[data-tour="name"]',
      advance: { kind: 'input' },
    };
    render(
      <>
        <input data-tour="name" aria-label="Name" />
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    const continueButton = screen.getByRole('button', { name: 'Turu tamamla' });
    expect(continueButton).toBeDisabled();
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Ali');
    expect(continueButton).toBeEnabled();
    expect(onFinish).not.toHaveBeenCalled();
    await userEvent.click(continueButton);
    expect(onFinish).toHaveBeenCalledOnce();
  });

  it('waits for a missing or disabled target and keeps route navigation separate', async () => {
    const onNavigate = vi.fn();
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'missing',
      title: 'Kontrol',
      body: 'Kontrol edin.',
      target: '[data-tour="target"]',
      route: '/target',
      advance: { kind: 'observe' },
      missing: 'Kontrol bulunamadı.',
    };
    const { rerender } = render(
      <>
        <button data-tour="target" disabled>
          Target
        </button>
        <GuidedTour
          open
          steps={[step]}
          onSkip={vi.fn()}
          onFinish={onFinish}
          onNavigate={onNavigate}
        />
      </>,
    );
    expect(screen.getByText('Kontrol bulunamadı.')).toBeInTheDocument();
    expect(screen.getByTestId('tour-spotlight')).toHaveAttribute(
      'data-tour-target',
      '[data-tour="target"]',
    );
    expect(screen.queryByRole('button', { name: 'Kontrol ettim' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Ekranı aç' })).not.toBeInTheDocument();
    rerender(
      <GuidedTour
        open
        steps={[step]}
        onSkip={vi.fn()}
        onFinish={onFinish}
        onNavigate={onNavigate}
      />,
    );
    await waitFor(() => expect(screen.queryByTestId('tour-spotlight')).not.toBeInTheDocument());
    await userEvent.click(screen.getByRole('button', { name: 'Ekranı aç' }));
    expect(onNavigate).toHaveBeenCalledWith('/target');
    expect(onFinish).not.toHaveBeenCalled();
    rerender(
      <>
        <button data-tour="target">Target</button>
        <GuidedTour
          open
          steps={[step]}
          onSkip={vi.fn()}
          onFinish={onFinish}
          onNavigate={onNavigate}
        />
      </>,
    );
    await waitFor(() =>
      expect(screen.getByTestId('tour-spotlight')).toHaveAttribute(
        'data-tour-target',
        '[data-tour="target"]',
      ),
    );
  });

  it('spotlights a mobile reveal control without completing the step', async () => {
    const onFinish = vi.fn();
    const step: TourStep = {
      id: 'nav',
      title: 'Menü',
      body: 'Açın.',
      target: '[data-tour="destination"]',
      revealTarget: '[data-tour="toggle"]',
      advance: { kind: 'click' },
    };
    const { rerender } = render(
      <>
        <button data-tour="toggle">Menu</button>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    expect(screen.getByTestId('tour-spotlight')).toHaveAttribute(
      'data-tour-target',
      '[data-tour="toggle"]',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Menu' }));
    expect(onFinish).not.toHaveBeenCalled();
    rerender(
      <>
        <button data-tour="toggle">Menu</button>
        <aside role="dialog" aria-modal="true" aria-label="Navigation">
          <button data-tour="destination">Destination</button>
        </aside>
        <GuidedTour open steps={[step]} onSkip={vi.fn()} onFinish={onFinish} />
      </>,
    );
    await waitFor(() =>
      expect(screen.getByTestId('tour-spotlight')).toHaveAttribute(
        'data-tour-target',
        '[data-tour="destination"]',
      ),
    );
    const dialog = screen.getByRole('dialog', { name: 'Navigation' });
    expect(within(dialog).getByTestId('onboarding-tour')).toBeInTheDocument();
    expect(within(dialog).getByTestId('tour-spotlight')).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: /turu atla/i })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Destination' }));
    expect(onFinish).toHaveBeenCalledOnce();
  });

  it('reveals the same target after a viewport resize and keeps the coachmark onscreen', async () => {
    render(
      <>
        <button data-tour="open">Open</button>
        <GuidedTour open steps={[clickSteps[0]!]} onSkip={vi.fn()} onFinish={vi.fn()} />
      </>,
    );
    const target = screen.getByRole('button', { name: 'Open' });
    const scrollIntoView = vi.fn();
    target.scrollIntoView = scrollIntoView;
    vi.spyOn(target, 'getBoundingClientRect').mockReturnValue({
      top: 2000,
      bottom: 2040,
      left: 20,
      right: 120,
      width: 100,
      height: 40,
    } as DOMRect);
    act(() => window.dispatchEvent(new Event('resize')));
    await waitFor(() => expect(scrollIntoView).toHaveBeenCalledOnce());
    expect(screen.queryByTestId('tour-spotlight')).not.toBeInTheDocument();
    const coach = screen.getByTestId('onboarding-tour');
    expect(Number.parseFloat(coach.style.top)).toBeLessThan(window.innerHeight);
  });

  it('reveals an unchanged target displaced by asynchronous page content', async () => {
    render(
      <>
        <main data-testid="page-content">
          <button data-tour="open">Open</button>
        </main>
        <GuidedTour open steps={[clickSteps[0]!]} onSkip={vi.fn()} onFinish={vi.fn()} />
      </>,
    );
    const target = screen.getByRole('button', { name: 'Open' });
    const scrollIntoView = vi.fn();
    target.scrollIntoView = scrollIntoView;
    let targetTop = 20;
    vi.spyOn(target, 'getBoundingClientRect').mockImplementation(
      () =>
        ({
          top: targetTop,
          bottom: targetTop + 40,
          left: 20,
          right: 120,
          width: 100,
          height: 40,
        }) as DOMRect,
    );
    targetTop = 2000;
    act(() => {
      screen.getByTestId('page-content').appendChild(document.createElement('div'));
    });
    await waitFor(() => expect(scrollIntoView).toHaveBeenCalledOnce());
  });
});

describe('useOnboardingTour', () => {
  it('shows each user and tenant once, and restart works after skip or finish', async () => {
    const { result, rerender } = renderHook(
      ({ selected, canAutoStart }) =>
        useOnboardingTour({ scope: selected, enabled: true, canAutoStart }),
      { initialProps: { selected: scope('tour-user-a'), canAutoStart: true } },
    );
    await waitFor(() => expect(result.current.open).toBe(true));
    act(() => result.current.skip());
    expect(result.current.open).toBe(false);
    rerender({ selected: scope('tour-user-b'), canAutoStart: true });
    await waitFor(() => expect(result.current.open).toBe(true));
    act(() => result.current.finish());
    rerender({ selected: scope('tour-user-b', 'other-tenant'), canAutoStart: true });
    await waitFor(() => expect(result.current.open).toBe(true));
    rerender({ selected: scope('tour-user-a'), canAutoStart: true });
    expect(result.current.open).toBe(false);
    act(() => result.current.start());
    expect(result.current.open).toBe(true);
  });

  it('waits for a ready scope and safe screen, then never reopens automatically after skip', async () => {
    const { result, rerender } = renderHook(
      ({ selected, canAutoStart }) =>
        useOnboardingTour({ scope: selected, enabled: true, canAutoStart }),
      { initialProps: { selected: undefined as TourScope | undefined, canAutoStart: false } },
    );
    rerender({ selected: scope('tour-user-ready'), canAutoStart: false });
    expect(result.current.open).toBe(false);
    rerender({ selected: scope('tour-user-ready'), canAutoStart: true });
    await waitFor(() => expect(result.current.open).toBe(true));
    act(() => result.current.skip());
    rerender({ selected: scope('tour-user-ready'), canAutoStart: false });
    rerender({ selected: scope('tour-user-ready'), canAutoStart: true });
    expect(result.current.open).toBe(false);
  });

  it('keeps the decision in memory if browser storage throws', async () => {
    const read = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw Error('blocked');
    });
    const write = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw Error('blocked');
    });
    try {
      const first = renderHook(() =>
        useOnboardingTour({ scope: scope('tour-user-storage'), enabled: true, canAutoStart: true }),
      );
      await waitFor(() => expect(first.result.current.open).toBe(true));
      act(() => first.result.current.skip());
      first.unmount();
      const second = renderHook(() =>
        useOnboardingTour({ scope: scope('tour-user-storage'), enabled: true, canAutoStart: true }),
      );
      expect(second.result.current.open).toBe(false);
    } finally {
      read.mockRestore();
      write.mockRestore();
    }
  });

  it('opens on first visit under Strict Mode effect replay', async () => {
    const { result } = renderHook(
      () =>
        useOnboardingTour({ scope: scope('tour-user-strict'), enabled: true, canAutoStart: true }),
      { wrapper: ({ children }: { children: ReactNode }) => <StrictMode>{children}</StrictMode> },
    );
    await waitFor(() => expect(result.current.open).toBe(true));
  });

  it('closes an unseen user tour on context change and re-evaluates on return', async () => {
    const { result, rerender } = renderHook(
      ({ selected, canAutoStart }) =>
        useOnboardingTour({ scope: selected, enabled: true, canAutoStart }),
      { initialProps: { selected: scope('tour-user-switch-a'), canAutoStart: true } },
    );
    await waitFor(() => expect(result.current.open).toBe(true));
    rerender({ selected: scope('tour-user-switch-b'), canAutoStart: false });
    expect(result.current.open).toBe(false);
    rerender({ selected: scope('tour-user-switch-a'), canAutoStart: false });
    expect(result.current.open).toBe(false);
    rerender({ selected: scope('tour-user-switch-a'), canAutoStart: true });
    await waitFor(() => expect(result.current.open).toBe(true));
  });
});
