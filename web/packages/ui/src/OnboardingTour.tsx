import { useTranslation } from '@kapsora/i18n';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Button } from './Button';

export interface TourStep {
  id: string;
  title: string;
  body: string;
  target: string;
  /** A control that reveals a hidden target, such as a mobile navigation toggle. */
  revealTarget?: string;
  route?: string;
  advance: { kind: 'observe' | 'click' | 'input' | 'navigate' };
  /** For navigation, the destination can satisfy the step even if it was already open. */
  completionTarget?: string;
  missing?: string;
}

export interface TourScope {
  userId?: string;
  tenantId?: string;
  app: string;
  version: string;
}

export interface UseOnboardingTourOptions {
  scope?: TourScope | undefined;
  enabled: boolean;
  /** The app has reached a safe starting screen and no other dialog is open. */
  canAutoStart: boolean;
}

const seenInMemory = new Set<string>();

function scopeKey(scope: TourScope | undefined): string | undefined {
  if (!scope) return undefined;
  const { userId, tenantId, app, version } = scope;
  if (!userId || !tenantId || !app || !version) return undefined;
  return `kapsora:tour:${[app, version, tenantId, userId].map(encodeURIComponent).join(':')}`;
}

function wasSeen(key: string): boolean {
  if (seenInMemory.has(key)) return true;
  try {
    return window.localStorage.getItem(key) === '1';
  } catch {
    return false;
  }
}

function markSeen(key: string): void {
  seenInMemory.add(key);
  try {
    window.localStorage.setItem(key, '1');
  } catch {
    // Keep the decision for this browser session when storage is unavailable.
  }
}

/** The first visit is shown once per browser, user, tenant, app and tour version. */
export function useOnboardingTour({ scope, enabled, canAutoStart }: UseOnboardingTourOptions) {
  const key = scopeKey(scope);
  const [state, setState] = useState<{ key: string | undefined; openedFor: string | undefined }>(
    () => ({ key, openedFor: undefined }),
  );
  if (state.key !== key) setState({ key, openedFor: undefined });

  useEffect(() => {
    let active = true;
    if (!key || !enabled) {
      queueMicrotask(() => {
        if (active) setState((previous) => ({ ...previous, openedFor: undefined }));
      });
      return () => {
        active = false;
      };
    }
    queueMicrotask(() => {
      if (!active) return;
      if (canAutoStart && !wasSeen(key))
        setState((previous) => (previous.key === key ? { ...previous, openedFor: key } : previous));
    });
    return () => {
      active = false;
    };
  }, [key, enabled, canAutoStart]);

  const start = useCallback(() => {
    if (!key || !enabled) return;
    setState((previous) => (previous.key === key ? { ...previous, openedFor: key } : previous));
  }, [key, enabled]);

  const close = useCallback(() => {
    if (!key) return;
    markSeen(key);
    setState((previous) =>
      previous.openedFor === key ? { ...previous, openedFor: undefined } : previous,
    );
  }, [key]);

  return {
    open: Boolean(key && enabled && state.key === key && state.openedFor === key),
    start,
    skip: close,
    finish: close,
  };
}

export interface GuidedTourProps {
  open: boolean;
  steps: readonly TourStep[];
  onSkip: () => void;
  onFinish: () => void;
  /** Opens the step's route without completing or skipping the step. */
  onNavigate?: ((path: string) => void) | undefined;
}

/** A compact coachmark anchored to a real, interactive page control. */
export function GuidedTour({ open, steps, onSkip, onFinish, onNavigate }: GuidedTourProps) {
  if (!open || steps.length === 0) return null;
  return (
    <GuidedTourContent steps={steps} onSkip={onSkip} onFinish={onFinish} onNavigate={onNavigate} />
  );
}

type Rect = Pick<DOMRect, 'top' | 'right' | 'bottom' | 'left' | 'width' | 'height'>;

function visible(element: Element): boolean {
  if (!element.isConnected) return false;
  for (let node: Element | null = element; node; node = node.parentElement) {
    if (node instanceof HTMLElement && node.hidden) return false;
    if (node.getAttribute('aria-hidden') === 'true') return false;
    const style = window.getComputedStyle(node);
    if (
      style.display === 'none' ||
      style.visibility === 'hidden' ||
      style.visibility === 'collapse'
    )
      return false;
  }
  const rect = element.getBoundingClientRect();
  // jsdom has no layout. In a browser, a zero-size control cannot be highlighted.
  return (
    (rect.width > 0 && rect.height > 0) ||
    (rect.width === 0 && rect.height === 0 && navigator.userAgent.includes('jsdom'))
  );
}

function findTarget(selector: string): HTMLElement | null {
  try {
    const matches = Array.from(document.querySelectorAll<HTMLElement>(selector));
    return (
      matches.find((element) => visible(element) && !blocked(element)) ??
      matches.find(visible) ??
      null
    );
  } catch {
    return null;
  }
}

function blocked(element: HTMLElement): boolean {
  return (
    element.matches(':disabled, [aria-disabled="true"]') || Boolean(element.closest('[inert]'))
  );
}

function valueOf(element: HTMLElement): string {
  if (
    element instanceof HTMLInputElement &&
    (element.type === 'checkbox' || element.type === 'radio')
  )
    return element.checked ? element.value.trim() || 'checked' : '';
  if (
    element instanceof HTMLInputElement ||
    element instanceof HTMLTextAreaElement ||
    element instanceof HTMLSelectElement
  )
    return element.value.trim();
  return element.isContentEditable ? (element.textContent?.trim() ?? '') : '';
}

function sameRect(a: Rect | null, b: Rect | null): boolean {
  return (
    a === b ||
    Boolean(
      a &&
      b &&
      a.top === b.top &&
      a.left === b.left &&
      a.width === b.width &&
      a.height === b.height,
    )
  );
}

function GuidedTourContent({ steps, onSkip, onFinish, onNavigate }: Omit<GuidedTourProps, 'open'>) {
  const { t } = useTranslation();
  const [index, setIndex] = useState(0);
  const [target, setTarget] = useState<HTMLElement | null>(null);
  const [revealing, setRevealing] = useState(false);
  const [targetBlocked, setTargetBlocked] = useState(false);
  const [modalBlocked, setModalBlocked] = useState(false);
  const [rect, setRect] = useState<Rect | null>(null);
  const [ready, setReady] = useState(false);
  const [interacted, setInteracted] = useState(false);
  const [observedCompletion, setObservedCompletion] = useState<{
    stepId: string;
    visible: boolean;
  } | null>(null);
  const [retry, setRetry] = useState(0);
  const [coachHeight, setCoachHeight] = useState(180);
  const coachRef = useRef<HTMLElement | null>(null);
  const spotlightRef = useRef<HTMLDivElement | null>(null);
  const initialValue = useRef('');
  const completionBaseline = useRef<{ element: HTMLElement | null; text: string } | null>(null);
  const previousFocus = useRef<HTMLElement | null>(null);
  const currentIndex = Math.min(index, Math.max(steps.length - 1, 0));
  const step = steps[currentIndex];
  const stepId = step?.id;
  const selector = step?.target;
  const revealSelector = step?.revealTarget;
  const completionSelector = step?.completionTarget;
  const kind = step?.advance.kind;

  useEffect(() => {
    previousFocus.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    return () => {
      if (previousFocus.current?.isConnected) previousFocus.current.focus();
    };
  }, []);

  const modalHost = target?.closest<HTMLElement>('[role="dialog"][aria-modal="true"]') ?? null;

  useEffect(() => {
    const element = coachRef.current;
    if (!element) return;
    const measure = () => {
      const height = element.scrollHeight;
      if (height > 0) setCoachHeight(Math.min(240, height));
    };
    const frame = requestAnimationFrame(measure);
    const resize = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
    resize?.observe(element);
    return () => {
      cancelAnimationFrame(frame);
      resize?.disconnect();
    };
  }, [modalHost]);

  useLayoutEffect(() => {
    if (!selector) return;
    let frame = 0;
    let revealOnRefresh = false;
    let lastManualScroll = 0;
    let observed: HTMLElement | null = null;
    const resize =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => schedule());
    const refresh = () => {
      frame = 0;
      const direct = findTarget(selector);
      const found = direct ?? (revealSelector ? findTarget(revealSelector) : null);
      const visibleModals = Array.from(
        document.querySelectorAll<HTMLElement>('[role="dialog"][aria-modal="true"]'),
      ).filter(visible);
      const frontModal = visibleModals.at(-1);
      setModalBlocked(Boolean(frontModal && (!found || !frontModal.contains(found))));
      const changed = found !== observed;
      setRevealing(Boolean(found && !direct));
      setTargetBlocked(Boolean(found && blocked(found)));
      if (changed) {
        if (observed) resize?.unobserve(observed);
        observed = found;
        if (found) resize?.observe(found);
        initialValue.current = found ? valueOf(found) : '';
        setTarget(found);
        setReady(false);
      }
      const shouldReveal = changed || revealOnRefresh;
      revealOnRefresh = false;
      if (found && shouldReveal) {
        const position = found.getBoundingClientRect();
        if (position.bottom > window.innerHeight - 12 || position.top < 12)
          found.scrollIntoView?.({ block: 'center', behavior: 'auto' });
      }
      const nextRect = found ? found.getBoundingClientRect() : null;
      setRect((old) => (sameRect(old, nextRect) ? old : nextRect));
    };
    const schedule = () => {
      if (!frame) frame = requestAnimationFrame(refresh);
    };
    const onResize = () => {
      revealOnRefresh = true;
      schedule();
    };
    const onManualScroll = () => {
      lastManualScroll = performance.now();
    };
    const onScrollKey = (event: KeyboardEvent) => {
      if (['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp', 'Home', 'End', ' '].includes(event.key))
        onManualScroll();
    };
    const isTourNode = (node: Node) =>
      node === coachRef.current ||
      node === spotlightRef.current ||
      (node instanceof Element &&
        Boolean(node.closest('[data-testid="onboarding-tour"], [data-testid="tour-spotlight"]')));
    const externalMutation = (record: MutationRecord) => {
      if (isTourNode(record.target)) return false;
      if (record.type !== 'childList') return true;
      const changed = [...record.addedNodes, ...record.removedNodes];
      return changed.length === 0 || changed.some((node) => !isTourNode(node));
    };
    refresh();
    const mutation = new MutationObserver((records) => {
      if (!records.some(externalMutation)) return;
      if (performance.now() - lastManualScroll > 600) revealOnRefresh = true;
      schedule();
    });
    mutation.observe(document.body, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: [
        'class',
        'style',
        'hidden',
        'disabled',
        'aria-hidden',
        'aria-modal',
        'role',
        'aria-disabled',
        'inert',
        'data-tour',
      ],
    });
    window.addEventListener('scroll', schedule, true);
    window.addEventListener('resize', onResize);
    window.addEventListener('wheel', onManualScroll, { passive: true });
    window.addEventListener('touchstart', onManualScroll, { passive: true });
    window.addEventListener('keydown', onScrollKey);
    return () => {
      if (frame) cancelAnimationFrame(frame);
      mutation.disconnect();
      resize?.disconnect();
      window.removeEventListener('scroll', schedule, true);
      window.removeEventListener('resize', onResize);
      window.removeEventListener('wheel', onManualScroll);
      window.removeEventListener('touchstart', onManualScroll);
      window.removeEventListener('keydown', onScrollKey);
    };
  }, [stepId, selector, revealSelector, retry]);

  useEffect(() => {
    if (!step || !target) return;
    const onClick = (event: MouseEvent) => {
      if (
        modalBlocked ||
        revealing ||
        targetBlocked ||
        kind !== 'click' ||
        !target.contains(event.target as Node)
      )
        return;
      if (completionSelector) {
        const marker = findTarget(completionSelector);
        completionBaseline.current = { element: marker, text: marker?.textContent ?? '' };
        setInteracted(true);
      } else advance();
    };
    const onInput = (event: Event) => {
      if (
        modalBlocked ||
        revealing ||
        targetBlocked ||
        kind !== 'input' ||
        !target.contains(event.target as Node)
      )
        return;
      setReady(valueOf(target) !== '' && valueOf(target) !== initialValue.current);
    };
    document.addEventListener('click', onClick, true);
    document.addEventListener('input', onInput);
    document.addEventListener('change', onInput);
    return () => {
      document.removeEventListener('click', onClick, true);
      document.removeEventListener('input', onInput);
      document.removeEventListener('change', onInput);
    };
    // The current step is intentionally captured for this target's event lifetime.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [stepId, target, kind, completionSelector, revealing, targetBlocked, modalBlocked]);

  useEffect(() => {
    if ((!interacted && kind !== 'navigate') || !completionSelector || modalBlocked) return;
    let frame = 0;
    const check = () => {
      frame = 0;
      const marker = findTarget(completionSelector);
      if (
        marker &&
        (kind === 'navigate' ||
          !completionBaseline.current?.element ||
          marker.textContent !== completionBaseline.current.text)
      )
        advance();
    };
    const schedule = () => {
      if (!frame) frame = requestAnimationFrame(check);
    };
    if (kind === 'navigate') schedule();
    else check();
    const mutation = new MutationObserver(schedule);
    mutation.observe(document.body, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ['class', 'style', 'hidden', 'aria-hidden', 'data-tour'],
    });
    return () => {
      mutation.disconnect();
      if (frame) cancelAnimationFrame(frame);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [interacted, completionSelector, stepId, kind, modalBlocked]);

  useEffect(() => {
    if (kind !== 'observe' || !completionSelector || !stepId) return;
    let frame = 0;
    const check = () => {
      frame = 0;
      const visibleNow = Boolean(findTarget(completionSelector));
      setObservedCompletion((current) =>
        current?.stepId === stepId && current.visible === visibleNow
          ? current
          : { stepId, visible: visibleNow },
      );
    };
    const schedule = () => {
      if (!frame) frame = requestAnimationFrame(check);
    };
    check();
    const mutation = new MutationObserver(schedule);
    mutation.observe(document.body, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ['class', 'style', 'hidden', 'aria-hidden', 'data-tour'],
    });
    return () => {
      mutation.disconnect();
      if (frame) cancelAnimationFrame(frame);
    };
  }, [kind, completionSelector, stepId]);

  useEffect(() => {
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        onSkip();
      }
    };
    document.addEventListener('keydown', escape);
    return () => document.removeEventListener('keydown', escape);
  }, [onSkip]);

  function advance() {
    if (currentIndex === steps.length - 1) onFinish();
    else {
      setReady(false);
      setInteracted(false);
      setIndex(currentIndex + 1);
    }
  }

  if (!step || modalBlocked) return null;
  const observeReady =
    !completionSelector || (observedCompletion?.stepId === step.id && observedCompletion.visible);
  const pad = 6;
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const left = rect ? Math.max(12, Math.min(rect.left, vw - 332)) : 12;
  const belowSpace = rect ? vh - rect.bottom - 24 : vh - 24;
  const aboveSpace = rect ? rect.top - 24 : vh - 24;
  const useBelow = !rect || belowSpace >= coachHeight || belowSpace >= aboveSpace;
  const available = Math.max(80, useBelow ? belowSpace : aboveSpace);
  const proposedTop = rect
    ? useBelow
      ? rect.bottom + 12
      : rect.top - 12 - Math.min(coachHeight, available)
    : Math.max(12, vh / 2 - coachHeight / 2);
  const top = Math.max(12, Math.min(vh - Math.min(coachHeight, available) - 12, proposedTop));
  const box = rect
    ? {
        left: Math.max(0, Math.min(vw, rect.left - pad)),
        top: Math.max(0, Math.min(vh, rect.top - pad)),
        right: Math.max(0, Math.min(vw, rect.right + pad)),
        bottom: Math.max(0, Math.min(vh, rect.bottom + pad)),
      }
    : null;

  const overlay = (
    <>
      {box && box.right > box.left && box.bottom > box.top ? (
        <div
          ref={spotlightRef}
          data-testid="tour-spotlight"
          data-tour-target={revealing ? step.revealTarget : step.target}
          aria-hidden="true"
          style={{
            position: 'fixed',
            zIndex: 9998,
            pointerEvents: 'none',
            border: '2px solid var(--color-primary)',
            borderRadius: 8,
            boxShadow: '0 0 0 9999px rgba(12, 19, 36, .62)',
            left: box.left,
            top: box.top,
            width: box.right - box.left,
            height: box.bottom - box.top,
          }}
        />
      ) : null}
      <section
        ref={coachRef}
        data-testid="onboarding-tour"
        data-step-id={step.id}
        data-target-selector={revealing ? step.revealTarget : step.target}
        role="region"
        aria-labelledby="tour-title"
        aria-describedby="tour-body"
        style={{
          position: 'fixed',
          zIndex: 9999,
          left,
          top,
          width: 'min(320px, calc(100vw - 24px))',
          maxHeight: `min(240px, ${available}px, calc(100dvh - 24px))`,
          overflowY: 'auto',
        }}
        className="rounded-xl border border-line-strong bg-surface-raised p-4 text-fg shadow-xl"
      >
        <p className="mb-1 text-xs text-fg-muted" aria-live="polite">
          {t('tour.progress', { current: currentIndex + 1, total: steps.length })}
        </p>
        <h2 id="tour-title" className="text-sm font-semibold">
          {step.title}
        </h2>
        <p id="tour-body" className="mt-1 text-sm leading-5">
          {step.body}
        </p>
        {revealing ? (
          <p className="mt-2 text-xs" role="status">
            {t('tour.reveal')}
          </p>
        ) : null}
        {!target || targetBlocked ? (
          <p className="mt-2 text-xs" role="status">
            {step.missing ?? (targetBlocked ? t('tour.disabled') : t('tour.waiting'))}
          </p>
        ) : null}
        {target && kind === 'click' && interacted && completionSelector ? (
          <p className="mt-2 text-xs" role="status">
            {t('tour.waitingResult')}
          </p>
        ) : null}
        {target && kind === 'observe' && !observeReady ? (
          <p className="mt-2 text-xs" role="status">
            {t('tour.waitingResult')}
          </p>
        ) : null}
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {target && !targetBlocked && !revealing && kind === 'observe' && observeReady ? (
            <Button size="sm" onClick={advance}>
              {currentIndex === steps.length - 1 ? t('tour.finish') : t('tour.observed')}
            </Button>
          ) : null}
          {target && !targetBlocked && !revealing && kind === 'input' ? (
            <Button size="sm" disabled={!ready} onClick={advance}>
              {currentIndex === steps.length - 1 ? t('tour.finish') : t('tour.continue')}
            </Button>
          ) : null}
          {!target || targetBlocked ? (
            <Button variant="secondary" size="sm" onClick={() => setRetry((value) => value + 1)}>
              {t('tour.retry')}
            </Button>
          ) : null}
          {!target && step.route && onNavigate ? (
            <Button
              data-testid="tour-screen-action"
              variant="secondary"
              size="sm"
              onClick={() => onNavigate(step.route!)}
            >
              {t('tour.openScreen')}
            </Button>
          ) : null}
          <Button variant="ghost" size="sm" onClick={onSkip}>
            {t('tour.skip')}
          </Button>
        </div>
      </section>
    </>
  );

  // When a reveal step opens a modal drawer, keep its controls inside that modal's
  // accessibility tree and focus loop. The target remains the real page control.
  return modalHost ? createPortal(overlay, modalHost) : overlay;
}
