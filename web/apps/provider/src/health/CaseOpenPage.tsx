import type { EligibilityCheckRequest, HealthCaseType } from '@kapsora/api-client';
import { formatDate, localToday, useTranslation } from '@kapsora/i18n';
import {
  Breadcrumb,
  Button,
  Card,
  FormField,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
  useToast,
} from '@kapsora/ui';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useLayoutEffect, useRef, useState, type FormEvent } from 'react';
import type { EligibilityCaseDraft } from '../eligibilityDraft';

import { EligibilityPane } from '../EligibilityPane';
import { MemberPicker, type PickedMember } from '../MemberPicker';
import { problemOf } from '../problems';
import { sessionFingerprint, useServices } from '../services';
import {
  useLiveEligibility,
  useProviderOrganizationId,
  useRequest,
  useServiceDefinitions,
} from '../queries';
import { useOpenCase } from './queries';
import { toInstant } from './words';

const CASE_TYPES: HealthCaseType[] = ['OUTPATIENT', 'INPATIENT', 'CHRONIC', 'MATERNITY', 'OTHER'];

/**
 * Opening a case: the person and the plan they are covered under, and what kind of care
 * this is. From a request the first two are already known and the form says so. On its
 * own, the desk names the member the way it does everywhere else — by name — and the
 * enrollment comes from the eligibility check, the one thing a provider may ask about a
 * member's coverage: it names the service the care is about, and the check answers with
 * the enrollment, or with the candidates when there is more than one to choose from.
 */
export function CaseOpenPage() {
  const search = useSearch({ from: '/app/cases/new' });
  const requestId = search.requestId ?? '';
  const token = requestId ? '' : (search.eligibilityDraft ?? '');
  const services = useServices();
  const draft = token ? services.eligibilityDrafts.read(token) : null;
  if (token && !draft) return <InvalidEligibilityDraft />;
  return (
    <CaseOpenForm key={`${requestId}:${token}`} requestId={requestId} token={token} draft={draft} />
  );
}

function InvalidEligibilityDraft() {
  const { t } = useTranslation();
  return (
    <>
      <PageHeader title={t('health.openCase.title')} />
      <Card className="max-w-2xl">
        <p role="status">{t('health.openCase.draftExpired')}</p>
        <Link to="/eligibility" className="text-primary mt-3 inline-block underline">
          {t('health.openCase.backToEligibility')}
        </Link>
      </Card>
    </>
  );
}

function CaseOpenForm({
  requestId,
  token,
  draft,
}: {
  requestId: string;
  token: string;
  draft: EligibilityCaseDraft | null;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const providerOrganizationId = useProviderOrganizationId();
  const services = useServices();
  const request = useRequest(requestId);
  const definitions = useServiceDefinitions();
  const open = useOpenCase();
  const active = useRef(true);
  const submitting = useRef(false);
  const formRevision = useRef(0);
  const revokeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useLayoutEffect(() => {
    if (revokeTimer.current !== null) clearTimeout(revokeTimer.current);
    active.current = true;
    return () => {
      active.current = false;
      // StrictMode replays effects without leaving the route. A real departure has no
      // immediate setup to cancel this revocation, so browser Back cannot reuse the draft.
      if (token)
        revokeTimer.current = setTimeout(() => services.eligibilityDrafts.revoke(token), 0);
    };
  }, [services, token]);

  const [picked, setPicked] = useState<PickedMember | null>(
    draft ? { id: draft.personId, displayName: draft.displayName } : null,
  );
  const [serviceDefinitionId, setServiceDefinitionId] = useState(draft?.serviceDefinitionId ?? '');
  const [quantity, setQuantity] = useState(draft?.quantity ?? '1');
  const [selection, setSelection] = useState({ scope: '', id: '' });
  const [draftChanged, setDraftChanged] = useState(false);
  const [caseType, setCaseType] = useState<HealthCaseType>('OUTPATIENT');
  const [openedAt, setOpenedAt] = useState(() => draft?.serviceDate ?? localToday());

  // A request already names the person and the enrollment; the form takes them as read.
  const linked = requestId !== '';
  const requestReadReady =
    linked &&
    !request.isPending &&
    !request.isFetching &&
    !request.error &&
    request.data?.data.id === requestId;
  const fromRequest = requestReadReady ? request.data!.data : null;
  const member: PickedMember | null = fromRequest
    ? { id: fromRequest.personId, displayName: fromRequest.personDisplayName }
    : picked;

  const selectionScope = JSON.stringify([
    member?.id,
    serviceDefinitionId,
    openedAt,
    quantity.trim(),
    providerOrganizationId,
  ]);
  const originalDraftScope = draft
    ? JSON.stringify([
        draft.personId,
        draft.serviceDefinitionId,
        draft.serviceDate,
        draft.quantity,
        providerOrganizationId,
      ])
    : '';
  const checkBody: EligibilityCheckRequest | null =
    !linked && member && serviceDefinitionId && openedAt && quantity.trim()
      ? {
          personId: member.id,
          serviceDate: openedAt,
          serviceItems: [{ serviceDefinitionId, quantity: quantity.trim() }],
          ...(providerOrganizationId ? { providerOrganizationId } : {}),
        }
      : null;
  const discovery = useLiveEligibility(checkBody, Boolean(token));
  const discoveryReady =
    checkBody !== null &&
    !discovery.isPending &&
    !discovery.isFetching &&
    !discovery.error &&
    !!discovery.data;
  const candidates = discoveryReady ? (discovery.data?.enrollmentCandidates ?? []) : [];
  const candidateId =
    selection.scope === selectionScope
      ? selection.id
      : draft &&
          !draftChanged &&
          selection.id === '' &&
          selection.scope === '' &&
          selectionScope === originalDraftScope
        ? draft.enrollmentId
        : '';
  const chosenCandidate = candidates.some((c) => c.enrollmentId === candidateId) ? candidateId : '';
  const selected = useLiveEligibility(
    checkBody && chosenCandidate ? { ...checkBody, enrollmentId: chosenCandidate } : null,
    Boolean(token),
  );
  const check = chosenCandidate ? selected : discovery;
  const eligibilityReady =
    discoveryReady &&
    !check.isPending &&
    !check.isFetching &&
    !check.error &&
    !!check.data &&
    (candidates.length === 0 || chosenCandidate !== '') &&
    (!chosenCandidate || check.data.enrollmentId === chosenCandidate) &&
    (!draft ||
      selectionScope !== originalDraftScope ||
      check.data.enrollmentId === draft.enrollmentId ||
      (candidates.length > 0 &&
        selection.scope === selectionScope &&
        selection.id === check.data.enrollmentId));
  const enrollmentId = fromRequest
    ? fromRequest.enrollmentId
    : eligibilityReady
      ? (check.data?.enrollmentId ?? '')
      : '';
  const staleDraft = Boolean(
    draft &&
    selectionScope === originalDraftScope &&
    discoveryReady &&
    !check.isPending &&
    !check.isFetching &&
    !check.error &&
    check.data &&
    check.data.enrollmentId &&
    check.data.enrollmentId !== draft.enrollmentId &&
    !(
      candidates.length > 0 &&
      selection.scope === selectionScope &&
      selection.id === check.data.enrollmentId
    ),
  );
  const ready =
    member !== null &&
    enrollmentId !== '' &&
    openedAt !== '' &&
    !open.isPending &&
    (linked ? requestReadReady : eligibilityReady);
  const sourceSignature = JSON.stringify([
    requestId,
    token,
    member?.id,
    serviceDefinitionId,
    openedAt,
    quantity.trim(),
    enrollmentId,
    providerOrganizationId,
    caseType,
    sessionFingerprint(services.store.getState()),
  ]);
  const currentSource = useRef(sourceSignature);
  useLayoutEffect(() => {
    currentSource.current = sourceSignature;
  }, [sourceSignature]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (
      !ready ||
      !member ||
      !active.current ||
      submitting.current ||
      (token && !services.eligibilityDrafts.read(token))
    )
      return;
    submitting.current = true;
    const submittedRevision = formRevision.current;
    const submittedSource = sourceSignature;
    try {
      const created = await open.mutateAsync({
        personId: member.id,
        enrollmentId,
        caseType,
        // The start of the chosen local day. `new Date('YYYY-MM-DD')` would be UTC midnight,
        // which until 03:00 in Türkiye is still in the future and refused as such.
        openedAt: toInstant(`${openedAt}T00:00`),
        ...(providerOrganizationId ? { providerOrganizationId } : {}),
        ...(fromRequest
          ? { serviceRequestId: fromRequest.id, programId: fromRequest.programId }
          : {}),
      });
      if (
        active.current &&
        formRevision.current === submittedRevision &&
        currentSource.current === submittedSource
      ) {
        toast.notify({ tone: 'success', title: t('health.openCase.created') });
        await navigate({ to: '/cases/$caseId', params: { caseId: created.data.id } });
      }
    } catch {
      // The problem is rendered below the form.
    } finally {
      submitting.current = false;
    }
  }

  return (
    <>
      <PageHeader
        title={t('health.openCase.title')}
        description={t('health.openCase.intro')}
        breadcrumb={
          <Breadcrumb
            items={[
              {
                label: t('health.cases.title'),
                render: (label) => <Link to="/cases">{label}</Link>,
              },
              { label: t('health.openCase.title') },
            ]}
          />
        }
      />
      <Card className="max-w-2xl">
        {linked && (request.isPending || request.isFetching) ? (
          <p
            className="text-fg-muted flex items-center gap-2 text-sm"
            role="status"
            aria-busy="true"
          >
            <Spinner /> {t('common.loading')}
          </p>
        ) : linked && (request.error || !requestReadReady) ? (
          <ProblemAlert
            problem={problemOf(request.error)}
            actions={
              <Button size="sm" variant="secondary" onClick={() => void request.refetch()}>
                {t('common.retry')}
              </Button>
            }
          />
        ) : (
          <form onSubmit={(e) => void submit(e)} className="grid gap-4" noValidate>
            <fieldset disabled={open.isPending} className="grid gap-4 border-0 p-0">
              {fromRequest ? (
                <p className="bg-info-soft text-fg rounded-md p-3 text-sm" role="status">
                  {t('health.openCase.fromRequest', { reference: fromRequest.reference })}
                </p>
              ) : null}
              {fromRequest ? (
                <FormField label={t('health.openCase.member')}>
                  <Input name="member" value={fromRequest.personDisplayName} readOnly />
                </FormField>
              ) : (
                <MemberPicker
                  member={picked}
                  onPick={(m) => {
                    setPicked(m);
                    formRevision.current += 1;
                    setSelection({ scope: '', id: '' });
                    setDraftChanged(true);
                  }}
                />
              )}
              <FormField
                label={t('health.openCase.openedAt')}
                required
                requiredLabel={t('common.requiredMark')}
              >
                <Input
                  name="openedAt"
                  type="date"
                  value={openedAt}
                  onChange={(e) => {
                    setOpenedAt(e.target.value);
                    formRevision.current += 1;
                    setSelection({ scope: '', id: '' });
                    setDraftChanged(true);
                  }}
                />
              </FormField>
              {member && !fromRequest ? (
                <FormField
                  label={t('health.openCase.service')}
                  hint={t('health.openCase.serviceHint')}
                  required
                  requiredLabel={t('common.requiredMark')}
                >
                  <Select
                    name="serviceDefinitionId"
                    value={serviceDefinitionId}
                    onChange={(e) => {
                      setServiceDefinitionId(e.target.value);
                      formRevision.current += 1;
                      setSelection({ scope: '', id: '' });
                      setDraftChanged(true);
                    }}
                    placeholder={t('common.none')}
                    options={(definitions.data ?? []).map((d) => ({
                      value: d.value,
                      label: d.label,
                    }))}
                  />
                </FormField>
              ) : null}
              {member && !fromRequest ? (
                <FormField
                  label={t('provider.newRequest.quantity')}
                  required
                  requiredLabel={t('common.requiredMark')}
                >
                  <Input
                    name="quantity"
                    value={quantity}
                    onChange={(e) => {
                      setQuantity(e.target.value);
                      formRevision.current += 1;
                      setSelection({ scope: '', id: '' });
                      setDraftChanged(true);
                    }}
                    inputMode="decimal"
                    className="text-right font-mono"
                  />
                </FormField>
              ) : null}
              {member && !fromRequest && definitions.error ? (
                <ProblemAlert
                  problem={problemOf(definitions.error)}
                  actions={
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => void definitions.refetch()}
                    >
                      {t('common.retry')}
                    </Button>
                  }
                />
              ) : null}
              {!linked ? (
                <EligibilityPane
                  check={{
                    asked: checkBody !== null,
                    isPending: !discoveryReady
                      ? discovery.isPending || discovery.isFetching
                      : check.isPending || check.isFetching,
                    error: discovery.error ?? check.error,
                    data:
                      discoveryReady && !check.isPending && !check.isFetching && !check.error
                        ? check.data
                        : undefined,
                  }}
                  note={t('health.openCase.eligibilityNote')}
                  onRetry={() => void (discovery.error ? discovery.refetch() : check.refetch())}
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
                    value={chosenCandidate}
                    onChange={(e) => {
                      formRevision.current += 1;
                      setSelection({ scope: selectionScope, id: e.target.value });
                      setDraftChanged(true);
                    }}
                    placeholder={t('common.none')}
                    options={candidates.map((c) => ({
                      value: c.enrollmentId,
                      label: `${c.planName} (${c.planCode}) · ${formatDate(c.validFrom)}${
                        c.validTo ? ` – ${formatDate(c.validTo)}` : ''
                      }`,
                    }))}
                  />
                </FormField>
              ) : null}
              {eligibilityReady && !enrollmentId && candidates.length === 0 ? (
                <p role="status" className="bg-warning-soft text-fg rounded-md p-3 text-sm">
                  {t('health.openCase.noEnrollment')}
                </p>
              ) : null}
              {staleDraft ? (
                <p role="status" className="bg-warning-soft text-fg rounded-md p-3 text-sm">
                  {t('health.openCase.draftChanged')}{' '}
                  <Link to="/eligibility" className="text-primary underline">
                    {t('health.openCase.backToEligibility')}
                  </Link>
                </p>
              ) : null}
              {eligibilityReady && enrollmentId && candidates.length === 0 ? (
                <p role="status" className="bg-info-soft text-fg rounded-md p-3 text-sm">
                  {t('health.openCase.resolvedEnrollment')}
                </p>
              ) : null}
              <FormField
                label={t('health.openCase.type')}
                required
                requiredLabel={t('common.requiredMark')}
              >
                <Select
                  name="caseType"
                  value={caseType}
                  onChange={(e) => {
                    formRevision.current += 1;
                    setCaseType(e.target.value as HealthCaseType);
                  }}
                  options={CASE_TYPES.map((type) => ({
                    value: type,
                    label: t(`health.caseType.${type}`),
                  }))}
                />
              </FormField>
              <ProblemAlert problem={open.error ? problemOf(open.error) : null} />
              {ready ? (
                <div>
                  <Button type="submit" loading={open.isPending}>
                    {t('health.openCase.submit')}
                  </Button>
                </div>
              ) : null}
            </fieldset>
          </form>
        )}
      </Card>
    </>
  );
}
