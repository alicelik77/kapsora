import { expect, it } from 'vitest';
import { EligibilityDraftStore } from './eligibilityDraft';

const draft = {
  personId: 'person-1',
  displayName: 'Person One',
  serviceDefinitionId: 'service-1',
  serviceDate: '2026-10-13',
  quantity: '2.00',
  enrollmentId: 'enrollment-1',
};

it('replaces old tokens and clears a draft when actor, tenant, or grants change', () => {
  const store = new EligibilityDraftStore();
  store.setContext('actor:tenant:scope-1');
  const old = store.issue(draft, 'actor:tenant:scope-1')!;
  const current = store.issue(draft, 'actor:tenant:scope-1')!;
  expect(store.read(old)).toBeNull();
  expect(store.read(current)?.quantity).toBe('2.00');
  store.setContext('actor:tenant:scope-2');
  expect(store.read(current)).toBeNull();
  expect(store.issue(draft, 'actor:tenant:scope-1')).toBeNull();
});
