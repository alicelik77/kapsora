import type { EligibilityCheckRequest } from '@kapsora/api-client';
import { useTranslation } from '@kapsora/i18n';
import { Button, FormField, Input, PageHeader, ProblemAlert, Select } from '@kapsora/ui';
import { useSession } from '@kapsora/auth';
import { useNavigate } from '@tanstack/react-router';
import { formatDate } from '@kapsora/i18n';
import { useState } from 'react';

import { EligibilityPane } from './EligibilityPane';
import { MemberPicker, type PickedMember } from './MemberPicker';
import { useLiveEligibility, useProviderOrganizationId, useServiceDefinitions } from './queries';
import { canOpen } from './access';
import { problemOf } from './problems';
import { useServices } from './services';
import { sessionFingerprint } from './services';

/**
 * The check on its own, without a request: the same pane the form shows, asked from a
 * form that stops at the question. It is the desk's first move when somebody only wants
 * to know, and it records an evaluation like any other check.
 */
export function EligibilityPage() {
  const { t } = useTranslation();
  const providerOrganizationId = useProviderOrganizationId();
  const definitions = useServiceDefinitions();
  const permissions = useSession((s) => s.activeTenant?.permissions ?? []);
  const activeTenant = useSession((s) => s.activeTenant);
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const services = useServices();
  const navigate = useNavigate();
  const [member, setMember] = useState<PickedMember | null>(null);
  const [definitionId, setDefinitionId] = useState('');
  const [serviceDate, setServiceDate] = useState(new Date().toISOString().slice(0, 10));
  const [quantity, setQuantity] = useState('1');
  const [selection, setSelection] = useState({ scope: '', id: '' });

  const body: EligibilityCheckRequest | null =
    !member || !definitionId || !serviceDate || !quantity.trim()
      ? null
      : {
          personId: member.id,
          serviceDate,
          ...(providerOrganizationId ? { providerOrganizationId } : {}),
          serviceItems: [{ serviceDefinitionId: definitionId, quantity: quantity.trim() }],
        };
  const check = useLiveEligibility(body);
  const scope = JSON.stringify([
    member?.id,
    definitionId,
    serviceDate,
    quantity.trim(),
    providerOrganizationId,
  ]);
  const discoveryReady =
    body !== null && !check.isPending && !check.isFetching && !check.error && !!check.data;
  const candidates = discoveryReady ? (check.data?.enrollmentCandidates ?? []) : [];
  const chosenCandidate =
    selection.scope === scope && candidates.some((c) => c.enrollmentId === selection.id)
      ? selection.id
      : '';
  const selected = useLiveEligibility(
    body && chosenCandidate ? { ...body, enrollmentId: chosenCandidate } : null,
  );
  const answer = chosenCandidate ? selected : check;
  const ready =
    discoveryReady &&
    !answer.isPending &&
    !answer.isFetching &&
    !answer.error &&
    !!answer.data &&
    (candidates.length === 0 || chosenCandidate !== '') &&
    (!chosenCandidate || answer.data.enrollmentId === chosenCandidate);
  const enrollmentId = ready ? (answer.data?.enrollmentId ?? '') : '';
  function resetSelection() {
    setSelection({ scope: '', id: '' });
  }
  function openCase() {
    if (
      !canOpen('caseOpen', permissions) ||
      !ready ||
      !enrollmentId ||
      !member ||
      !definitionId ||
      !serviceDate
    )
      return;
    const expectedContext = `${actorId}:${JSON.stringify(activeTenant ?? null)}`;
    if (sessionFingerprint(services.store.getState()) !== expectedContext) return;
    const token = services.eligibilityDrafts.issue(
      {
        personId: member.id,
        displayName: member.displayName,
        serviceDefinitionId: definitionId,
        serviceDate,
        quantity: quantity.trim(),
        enrollmentId,
      },
      expectedContext,
    );
    if (!token) return;
    void navigate({ to: '/cases/new', search: { eligibilityDraft: token } });
  }

  return (
    <>
      <PageHeader
        title={t('provider.eligibility.title')}
        description={t('provider.eligibility.intro')}
      />
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <form
          className="border-line bg-surface-raised grid gap-5 rounded-xl border p-4 sm:p-6"
          noValidate
          onSubmit={(e) => e.preventDefault()}
          data-testid="eligibility-form"
          data-tour="eligibility-screen"
        >
          <MemberPicker
            member={member}
            onPick={(picked) => {
              setMember(picked);
              resetSelection();
            }}
          />
          <div className="grid gap-4 md:grid-cols-3">
            <FormField
              label={t('provider.newRequest.service')}
              required
              requiredLabel={t('common.requiredMark')}
            >
              <Select
                name="serviceDefinitionId"
                data-tour="eligibility-service"
                value={definitionId}
                onChange={(e) => {
                  setDefinitionId(e.target.value);
                  resetSelection();
                }}
                placeholder={t('common.none')}
                options={(definitions.data ?? []).map((d) => ({ value: d.value, label: d.label }))}
              />
            </FormField>
            <FormField
              label={t('provider.newRequest.serviceDate')}
              required
              requiredLabel={t('common.requiredMark')}
            >
              <Input
                name="serviceDate"
                data-tour="eligibility-date"
                type="date"
                value={serviceDate}
                onChange={(e) => {
                  setServiceDate(e.target.value);
                  resetSelection();
                }}
              />
            </FormField>
            <FormField
              label={t('provider.newRequest.quantity')}
              required
              requiredLabel={t('common.requiredMark')}
            >
              <Input
                name="quantity"
                data-tour="eligibility-quantity"
                value={quantity}
                onChange={(e) => {
                  setQuantity(e.target.value);
                  resetSelection();
                }}
                inputMode="decimal"
                className="text-right font-mono"
              />
            </FormField>
          </div>
          {definitions.error ? (
            <ProblemAlert
              problem={problemOf(definitions.error)}
              actions={
                <Button size="sm" variant="secondary" onClick={() => void definitions.refetch()}>
                  {t('common.retry')}
                </Button>
              }
            />
          ) : null}
          {candidates.length > 0 ? (
            <FormField
              label={t('health.openCase.enrollment')}
              hint={t('health.openCase.candidatesHint')}
              required
              requiredLabel={t('common.requiredMark')}
            >
              <Select
                name="enrollmentId"
                data-tour={ready ? undefined : 'eligibility-next'}
                value={chosenCandidate}
                onChange={(e) => setSelection({ scope, id: e.target.value })}
                placeholder={t('common.none')}
                options={candidates.map((c) => ({
                  value: c.enrollmentId,
                  label: `${c.planName} (${c.planCode}) · ${formatDate(c.validFrom)}${c.validTo ? ` – ${formatDate(c.validTo)}` : ''}`,
                }))}
              />
            </FormField>
          ) : null}
          {ready && !enrollmentId && candidates.length === 0 ? (
            <p role="status" className="bg-warning-soft rounded-md p-3 text-sm">
              {t('health.openCase.noEnrollment')}
            </p>
          ) : null}
          {ready && enrollmentId && canOpen('caseOpen', permissions) ? (
            <div>
              <Button type="button" onClick={openCase}>
                {t('provider.eligibility.openCase')}
              </Button>
              <p className="text-fg-muted mt-2 text-xs">{t('health.openCase.eligibilityNote')}</p>
            </div>
          ) : null}
        </form>
        <EligibilityPane
          resultReady={ready}
          check={{
            asked: body !== null,
            isPending: !discoveryReady
              ? check.isPending || check.isFetching
              : answer.isPending || answer.isFetching,
            error: check.error ?? answer.error,
            data:
              discoveryReady && !answer.isPending && !answer.isFetching && !answer.error
                ? answer.data
                : undefined,
          }}
          onRetry={() => void (check.error ? check.refetch() : answer.refetch())}
        />
      </div>
    </>
  );
}
