import type { Claim, components } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Breadcrumb,
  Button,
  Card,
  EmptyState,
  FormField,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
} from '@kapsora/ui';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useRef, useState, type FormEvent } from 'react';

import { problemOf } from '../problems';
import { useOps } from '../services';
import { PurposeDialog } from '../../../backoffice/src/health/PurposeDialog';
import { accessFor, needsPurpose, useAccessState } from '../../../backoffice/src/health/access';
import { ReportCandidateSelect } from './ReportCandidateSelect';
import { claimConsequence, claimDecimal, validClaimDecimal } from './numbers';
import { useCaseSource, useCaseSources, useClaim, useCreateFromCase } from './queries';

type Detail = components['schemas']['ClaimCaseSourceDetail'];
type SourceLine = components['schemas']['ClaimCaseSourceLine'];
type Body = components['schemas']['CreateClaimFromCase'];

/** Financial handoff: service choices come from the scoped episode, not the clinical API. */
export function ClaimNewPage() {
  const { t } = useTranslation();
  const tenantId = useTenantId();
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const search = useSearch({ from: '/app/claims/new' });
  const repeatClaimId = search.repeatClaimId ?? '';
  const repeat = useClaim(repeatClaimId, Boolean(repeatClaimId));
  const [selected, setSelected] = useState(search.caseId ?? '');
  const [locked, setLocked] = useState(false);
  const sources = useCaseSources();
  const source = useCaseSource(selected);
  const rows = sources.data?.pages.flatMap((p) => p.items) ?? [];
  const selectedSource = source.data?.data.source;
  const choices =
    selectedSource && !rows.some((r) => r.caseId === selectedSource.caseId)
      ? [selectedSource, ...rows]
      : rows;
  return (
    <>
      <PageHeader
        title={repeatClaimId ? t('claims.repeat.title') : t('claims.create.title')}
        description={repeatClaimId ? t('claims.repeat.intro') : t('claims.handoff.intro')}
        breadcrumb={
          <Breadcrumb
            items={[
              { label: t('claims.title'), render: (label) => <Link to="/claims">{label}</Link> },
              { label: t('claims.create.title') },
            ]}
          />
        }
      />
      <div className="grid max-w-4xl gap-4">
        {repeatClaimId && repeat.isPending ? (
          <p role="status">
            <Spinner /> {t('common.loading')}
          </p>
        ) : null}
        {repeatClaimId && repeat.error ? (
          <ProblemAlert page problem={problemOf(repeat.error)} />
        ) : null}
        {repeat.data ? (
          <Card>
            <p className="text-sm">
              {t('claims.repeat.source', { reference: repeat.data.data.reference })}
            </p>
            <p className="text-fg-muted mt-1 text-sm">{t('claims.repeat.sourceHint')}</p>
            {repeat.data.data.status === 'DRAFT' || repeat.data.data.status === 'RETURNED' ? (
              <p role="alert" className="text-danger mt-2 text-sm">
                {t('claims.repeat.savedSourceRequired')}
              </p>
            ) : null}
            {!locked ? (
              <Link to="/claims/$claimId" params={{ claimId: repeat.data.data.id }}>
                <Button size="sm" variant="ghost">
                  {t('claims.repeat.cancel')}
                </Button>
              </Link>
            ) : null}
          </Card>
        ) : null}
        <Card>
          <FormField label={t('claims.handoff.case')} hint={t('claims.handoff.caseHint')}>
            <Select
              name="caseSource"
              value={selected}
              disabled={locked || sources.isPending}
              onChange={(e) => setSelected(e.target.value)}
              placeholder={t('claims.handoff.choose')}
              options={choices.map((r) => ({
                value: r.caseId,
                label: `${r.personDisplayName} · ${r.requestReference} · ${formatDate(r.serviceDate)}`,
              }))}
            />
          </FormField>
          {sources.isPending ? (
            <p role="status" className="mt-3 flex items-center gap-2 text-sm">
              <Spinner />
              {t('common.loading')}
            </p>
          ) : null}
          {sources.error ? (
            <div className="mt-3">
              <ProblemAlert problem={problemOf(sources.error)} />
              <Button variant="secondary" onClick={() => void sources.refetch()}>
                {t('common.retry')}
              </Button>
            </div>
          ) : null}
          {sources.hasNextPage ? (
            <Button
              variant="ghost"
              size="sm"
              disabled={locked}
              loading={sources.isFetchingNextPage}
              onClick={() => void sources.fetchNextPage()}
            >
              {t('claims.handoff.more')}
            </Button>
          ) : null}
        </Card>
        {!sources.isPending && !sources.error && rows.length === 0 && !selected ? (
          <EmptyState
            title={t('claims.handoff.empty')}
            description={t('claims.handoff.emptyHint')}
          />
        ) : null}
        {selected && source.isPending ? (
          <p role="status" className="flex items-center gap-2 text-sm">
            <Spinner />
            {t('common.loading')}
          </p>
        ) : null}
        {selected && source.error ? (
          <Card>
            <ProblemAlert problem={problemOf(source.error)} />
            <Button variant="secondary" onClick={() => void source.refetch()}>
              {t('common.retry')}
            </Button>
          </Card>
        ) : null}
        {source.data && !source.error && (!repeatClaimId || repeat.data) ? (
          <Charges
            key={`${tenantId}:${actorId}:${selected}:${source.data.etag}:${repeatClaimId}`}
            detail={source.data.data}
            etag={source.data.etag}
            repeatClaim={repeat.data?.data}
            onLock={setLocked}
            onReload={async () => {
              await source.refetch();
              setLocked(false);
            }}
          />
        ) : null}
      </div>
    </>
  );
}

/**
 * One plain sentence: what this charge takes from the authorization and what it leaves. When
 * the authorization holds money for the line, it also names the amount held, as the server
 * holds it, and says the claim draws only the payer amount from it. The screen computes no
 * money: what the payer pays is decided after submit.
 */
function ChargeConsequence({ line, used }: { line: SourceLine; used: string }) {
  const { t, i18n } = useTranslation();
  const figures = claimConsequence(line.quantity, used, i18n.language.startsWith('tr') ? ',' : '.');
  if (!figures) return null;
  const unit = t(`units.${line.unitType}`);
  return (
    <p className="mt-1 text-sm" data-testid="claim-charge-consequence">
      {line.heldAmount && line.currencyCode
        ? t('claims.handoff.consequenceMoney', {
            ...figures,
            unit,
            held: formatMoney(line.heldAmount, line.currencyCode),
          })
        : t('claims.handoff.consequence', { ...figures, unit })}
    </p>
  );
}

function Charges({
  detail,
  etag,
  repeatClaim,
  onLock,
  onReload,
}: {
  detail: Detail;
  etag: string;
  repeatClaim?: Claim | undefined;
  onLock: (locked: boolean) => void;
  onReload: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const create = useCreateFromCase();
  const ops = useOps();
  const tenantId = useTenantId();
  const canClinical = usePermission('health.clinical.read');
  const gate = useAccessState(detail.source.caseId);
  const access = accessFor(gate.state);
  const caseQuery = useQuery({
    queryKey: ['provider', tenantId, 'claim-handoff-case', detail.source.caseId, access ?? null],
    queryFn: () => ops.health.getCase(tenantId, detail.source.caseId, access),
    enabled: canClinical,
    retry: false,
  });
  const caseRecord = caseQuery.data?.data;
  const [lines, setLines] = useState<
    (Body['lines'][number] & { selected: boolean; medicalReportId: string })[]
  >(() =>
    detail.lines.map((line) => ({
      serviceDefinitionId: line.serviceDefinitionId,
      quantity: line.quantity,
      lineAmount: '',
      medicalReportId: '',
      selected:
        !repeatClaim ||
        repeatClaim.lines.some((old) => old.serviceDefinitionId === line.serviceDefinitionId),
    })),
  );
  const [dateConfirmed, setDateConfirmed] = useState(!repeatClaim);
  const attempt = useRef<{ body: Body; etag: string; key: string } | null>(null);
  const pending = useRef(false);
  const [frozen, setFrozen] = useState(false);
  const valid =
    lines.some((line) => line.selected) &&
    dateConfirmed &&
    (!repeatClaim ||
      (repeatClaim.caseId !== detail.source.caseId &&
        repeatClaim.status !== 'DRAFT' &&
        repeatClaim.status !== 'RETURNED')) &&
    lines.every(
      (line) =>
        !line.selected ||
        (validClaimDecimal(line.quantity, true) && validClaimDecimal(line.lineAmount)),
    );
  const issue = create.error ? problemOf(create.error) : null;
  const definiteRefusal =
    issue &&
    issue.status >= 400 &&
    issue.status < 500 &&
    ![408, 429].includes(issue.status) &&
    issue.code !== 'IDEMPOTENCY_IN_PROGRESS';
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending.current || (!valid && !attempt.current)) return;
    attempt.current ??= {
      body: {
        lines: lines
          .filter((line) => line.selected)
          .map((line) => ({
            serviceDefinitionId: line.serviceDefinitionId,
            quantity: claimDecimal(line.quantity),
            lineAmount: claimDecimal(line.lineAmount),
            ...(caseRecord?.projection === 'CLINICAL' && line.medicalReportId
              ? { medicalReportId: line.medicalReportId }
              : {}),
          })),
      },
      etag,
      key: crypto.randomUUID(),
    };
    pending.current = true;
    setFrozen(true);
    onLock(true);
    try {
      const created = await create.mutateAsync({
        caseId: detail.source.caseId,
        ...attempt.current,
      });
      await navigate({ to: '/claims/$claimId', params: { claimId: created.data.id } });
    } catch {
      // Uncertain retries retain the exact body, version and key in this form only.
    } finally {
      pending.current = false;
    }
  }
  async function reopen() {
    await onReload();
    attempt.current = null;
    setFrozen(false);
    onLock(false);
    create.reset();
  }
  return (
    <form onSubmit={(e) => void submit(e)} className="grid gap-4" data-testid="case-claim-form">
      <Card>
        <h2 className="text-base font-semibold">{t('claims.handoff.charges')}</h2>
        <p className="text-fg-muted mb-4 mt-1 text-sm">
          {t('claims.handoff.date', { date: formatDate(detail.source.serviceDate) })}
        </p>
        {repeatClaim ? (
          <div className="mb-4 grid gap-2">
            <p className="text-sm">{t('claims.repeat.targetHint')}</p>
            {repeatClaim.caseId === detail.source.caseId ? (
              <p role="alert" className="text-danger text-sm">
                {t('claims.repeat.sameSource')}
              </p>
            ) : null}
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={dateConfirmed}
                disabled={frozen}
                onChange={(e) => setDateConfirmed(e.target.checked)}
              />
              {t('claims.repeat.confirmDate', { date: formatDate(detail.source.serviceDate) })}
            </label>
            <p className="text-fg-muted text-xs">{t('claims.repeat.resetHint')}</p>
          </div>
        ) : null}
        <div className="grid gap-4">
          {needsPurpose(caseQuery.error) && !gate.state.purpose && !gate.state.declined ? (
            <PurposeDialog
              open
              defaultPurpose="TREATMENT"
              onGrant={gate.grant}
              onDecline={gate.decline}
            />
          ) : null}
          {caseQuery.error && !needsPurpose(caseQuery.error) ? (
            <ProblemAlert problem={problemOf(caseQuery.error)} />
          ) : null}
          {detail.lines.map((line, index) => (
            <div
              key={line.serviceDefinitionId}
              className="grid gap-3 border-t pt-4 sm:grid-cols-[minmax(0,1fr)_8rem_12rem]"
            >
              <div>
                <label className="mb-1 flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={lines[index]!.selected}
                    disabled={frozen}
                    onChange={(e) =>
                      setLines((all) =>
                        all.map((l, i) =>
                          i === index
                            ? {
                                ...l,
                                selected: e.target.checked,
                                medicalReportId: e.target.checked ? l.medicalReportId : '',
                              }
                            : l,
                        ),
                      )
                    }
                  />
                  {t('claims.repeat.includeService')}
                </label>
                <p className="font-medium">{line.serviceName}</p>
                <p className="text-fg-muted mt-1 text-sm">
                  {t('claims.handoff.reserved', {
                    quantity: line.quantity,
                    unit: t(`units.${line.unitType}`),
                  })}
                </p>
                {/* A stay line counts nights of the stay, not what an authorization still holds. */}
                {lines[index]!.selected && !line.stayBillingEvidence ? (
                  <ChargeConsequence line={line} used={lines[index]!.quantity} />
                ) : null}
              </div>
              <FormField
                label={t('claims.lines.quantity')}
                error={
                  lines[index]!.selected && !validClaimDecimal(lines[index]!.quantity, true)
                    ? t('claims.handoff.quantityError')
                    : undefined
                }
                required={lines[index]!.selected}
                requiredLabel={t('common.requiredMark')}
              >
                <Input
                  name={`lines.${index}.quantity`}
                  value={lines[index]!.quantity}
                  disabled={frozen || !lines[index]!.selected}
                  inputMode="decimal"
                  className="text-right font-mono tabular-nums"
                  onChange={(e) =>
                    setLines((all) =>
                      all.map((l, i) => (i === index ? { ...l, quantity: e.target.value } : l)),
                    )
                  }
                />
              </FormField>
              <FormField
                label={t('claims.handoff.amount')}
                error={
                  lines[index]!.selected && !validClaimDecimal(lines[index]!.lineAmount)
                    ? t('claims.handoff.amountError')
                    : undefined
                }
                required={lines[index]!.selected}
                requiredLabel={t('common.requiredMark')}
              >
                <Input
                  name={`lines.${index}.lineAmount`}
                  value={lines[index]!.lineAmount}
                  disabled={frozen || !lines[index]!.selected}
                  inputMode="decimal"
                  className="text-right font-mono tabular-nums"
                  onChange={(e) =>
                    setLines((all) =>
                      all.map((l, i) => (i === index ? { ...l, lineAmount: e.target.value } : l)),
                    )
                  }
                />
              </FormField>
              {caseRecord &&
              caseRecord.projection === 'CLINICAL' &&
              caseRecord.providerOrganizationId ? (
                <div className="sm:col-span-3">
                  <ReportCandidateSelect
                    scope={{
                      programId: caseRecord.programId,
                      personId: caseRecord.personId,
                      caseId: caseRecord.id,
                      providerOrganizationId: caseRecord.providerOrganizationId,
                      serviceDefinitionId: line.serviceDefinitionId,
                      serviceDate: line.stayBillingEvidence?.startDate ?? detail.source.serviceDate,
                    }}
                    value={lines[index]!.medicalReportId}
                    onChange={(id) =>
                      setLines((all) =>
                        all.map((item, i) =>
                          i === index ? { ...item, medicalReportId: id } : item,
                        ),
                      )
                    }
                    disabled={frozen || !lines[index]!.selected}
                    clinical
                    accessOverride={access}
                  />
                </div>
              ) : null}
            </div>
          ))}
        </div>
        <p className="text-fg-muted mt-4 text-sm">{t('claims.handoff.links')}</p>
      </Card>
      <ProblemAlert problem={issue} />
      {frozen && issue && !definiteRefusal ? (
        <p role="status" className="text-sm">
          {t('claims.handoff.uncertain')}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="submit"
          disabled={(!valid && !frozen) || Boolean(definiteRefusal)}
          loading={create.isPending}
        >
          {frozen && issue ? t('common.retry') : t('claims.create.submit')}
        </Button>
        {definiteRefusal ? (
          <Button variant="secondary" onClick={() => void reopen()}>
            {t('claims.handoff.edit')}
          </Button>
        ) : null}
      </div>
      {repeatClaim && !frozen ? (
        <p className="text-fg-muted text-xs">{t('claims.repeat.unsaved')}</p>
      ) : null}
    </form>
  );
}
