import type { Claim, ClaimException, ClaimLine } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import {
  formatDate,
  formatDateTime,
  formatDeduction,
  formatMoney,
  isZeroDecimal,
  useTranslation,
} from '@kapsora/i18n';
import {
  Badge,
  Breadcrumb,
  Button,
  Card,
  CodeLabel,
  Dialog,
  FormField,
  HelpHint,
  Input,
  PageHeader,
  ProblemAlert,
  ServiceLabel,
  Spinner,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
  useMinWidth,
  useToast,
} from '@kapsora/ui';
import { Link, useParams } from '@tanstack/react-router';
import { useLayoutEffect, useRef, useState } from 'react';

import { usePersonName } from '../health/queries';
import { REASON_CODE, claimTone, qty } from '../health/words';
import { problemOf } from '../problems';
import { useServiceName } from '../queries';
import { LinesEditor, draftFrom, linesValid, toNewLines, type DraftLine } from './LinesEditor';
import { ReportCandidateSelect } from './ReportCandidateSelect';
import {
  useClaim,
  useClaimCommands,
  useClaimVersion,
  useClaimVersions,
  useReadiness,
} from './queries';

/**
 * The service by its catalogue name with the code beside it. The line carries the name when the
 * server could read the definition; only a line without it falls back to the catalogue read.
 */
function ServiceCell({ line }: { line: ClaimLine }) {
  const lookedUp = useServiceName(line.serviceName ? null : line.serviceDefinitionId);
  const name = line.serviceName ?? lookedUp;
  return <ServiceLabel name={name} code={line.serviceCode} pending={name === undefined} />;
}

/**
 * The claim's decided totals, as the server summed them: the figures block, approved
 * emphasised, payer and member beside it. The claim carries them only once every line is
 * decided and in one currency; before that the block is absent, because a partial sum would
 * read as the answer.
 *
 * When something was taken off (or given back) after the decision — an icmal cut spread over
 * the invoice's claims, a recovery, a correction — the block reads as a small sum, every figure
 * the server's: the lines' approved total, the adjustment as a deduction, then the net approved
 * total emphasised and the shares after it, with the sentence that says why the two differ.
 */
function DecidedTotals({ claim }: { claim: Claim }) {
  const { t } = useTranslation();
  if (!claim.approvedTotal || !claim.currencyCode) return null;
  const currency = claim.currencyCode;
  const adjusted = Boolean(
    claim.lineTotal && claim.adjustmentTotal && !isZeroDecimal(claim.adjustmentTotal),
  );
  const rule = adjusted ? 'border-border border-t pt-1' : '';
  return (
    <div className="mt-4" data-testid="claim-decided-totals">
      <h3 className="text-sm font-semibold">{t('claims.totals.title')}</h3>
      <dl className="mt-2 grid max-w-sm grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm">
        {adjusted ? (
          <>
            <dt className="text-fg-muted">{t('claims.totals.lineTotal')}</dt>
            <dd className="text-right font-mono tabular-nums" data-testid="claim-total-lines">
              {formatMoney(claim.lineTotal, currency)}
            </dd>
            <dt className="text-fg-muted inline-flex items-center gap-1.5">
              {t('claims.totals.adjustment')}
              <HelpHint term="kesinti" />
            </dt>
            <dd className="text-right font-mono tabular-nums" data-testid="claim-total-adjustment">
              {formatDeduction(claim.adjustmentTotal, currency)}
            </dd>
          </>
        ) : null}
        <dt className={`font-medium ${rule}`}>
          {adjusted ? t('claims.totals.netTotal') : t('claims.readiness.approvedTotal')}
        </dt>
        <dd
          className={`text-right font-mono text-base font-semibold tabular-nums ${rule}`}
          data-testid="claim-total-approved"
        >
          {formatMoney(claim.approvedTotal, currency)}
        </dd>
        {claim.payerTotal ? (
          <>
            <dt className="text-fg-muted">{t('claims.readiness.payerTotal')}</dt>
            <dd className="text-right font-mono tabular-nums" data-testid="claim-total-payer">
              {formatMoney(claim.payerTotal, currency)}
            </dd>
          </>
        ) : null}
        {claim.memberTotal ? (
          <>
            <dt className="text-fg-muted">{t('claims.readiness.memberTotal')}</dt>
            <dd className="text-right font-mono tabular-nums" data-testid="claim-total-member">
              {formatMoney(claim.memberTotal, currency)}
            </dd>
          </>
        ) : null}
      </dl>
      {adjusted ? (
        <>
          <p className="text-fg-muted mt-2 max-w-prose text-sm" data-testid="claim-total-adjusted">
            {claim.adjustmentTotal!.trim().startsWith('-')
              ? t('claims.totals.increased')
              : t('claims.totals.reduced')}
          </p>
        </>
      ) : (
        <p className="text-fg-muted mt-1 text-xs">{t('claims.totals.note')}</p>
      )}
    </div>
  );
}

function SpecialtyDetails({ line }: { line: ClaimLine }) {
  const { t } = useTranslation();
  if (!line.deviceItem && !line.surgery && !line.pricingEvidence) return null;
  const evidence = line.pricingEvidence;
  return (
    <div className="text-fg-muted mt-1 grid gap-0.5 text-xs">
      {line.deviceItem ? (
        <span>
          {t('claims.specialty.device')}:{' '}
          <span className="font-mono">{line.deviceItem.barcode}</span>
          {' · '}
          {line.deviceItem.codeSystemCode}/{line.deviceItem.codeSystemVersion}
        </span>
      ) : null}
      {line.surgery ? (
        <span>
          {t('claims.specialty.surgery')}:{' '}
          <span className="font-mono">{line.surgery.operatorPractitionerId}</span>
          {line.surgery.specialCircumstanceCodes.length
            ? ` · ${line.surgery.specialCircumstanceCodes.join(', ')}`
            : ''}
        </span>
      ) : null}
      {evidence ? (
        <span>
          {t('claims.specialty.base')}: {evidence.baseContractAmount} ·{' '}
          {t('claims.specialty.result')}: {evidence.resultingContractAmount}
          {evidence.appliedCriterionCodes.length
            ? ` · ${t('claims.specialty.applied')}: ${evidence.appliedCriterionCodes.join(', ')}`
            : ''}
          {evidence.unpricedCriterionCodes.length
            ? ` · ${t('claims.specialty.unpriced')}: ${evidence.unpricedCriterionCodes.join(', ')}`
            : ''}
        </span>
      ) : null}
    </div>
  );
}

/** The statuses in which the payer is still looking at the claim. */
const UNDER_REVIEW: ReadonlySet<Claim['status']> = new Set([
  'SUBMITTED',
  'AUTO_ADJUDICATED',
  'PENDING_MEDICAL',
  'PENDING_FINANCIAL',
]);

/** The exceptions panel: why a person is looking at this claim at all, before anything else. */
function Exceptions({ items, status }: { items: ClaimException[]; status: Claim['status'] }) {
  const { t } = useTranslation();
  if (items.length === 0) return null;
  // Once decided the panel is what the system found at submission, not why it is in review.
  const reviewing = UNDER_REVIEW.has(status);
  return (
    <Card data-testid="claim-exceptions">
      <h2 className="text-base font-semibold">
        {t(reviewing ? 'claims.exceptions.title' : 'claims.exceptions.titleDecided')}
      </h2>
      <p className="text-fg-muted mt-1 text-sm">{t('claims.exceptions.intro')}</p>
      <ul className="mt-3 grid gap-2 text-sm">
        {items.map((e, index) => (
          <li key={index} className="flex flex-wrap items-baseline gap-2">
            {e.lineNo ? (
              <span className="text-fg-muted">{t('claims.exceptions.line', { n: e.lineNo })}</span>
            ) : null}
            <span className="font-medium">
              {t(`claims.exceptions.codes.${e.code}`, { defaultValue: e.code })}
            </span>
            <Badge tone="neutral">{t(`claims.stage.${e.stage}`)}</Badge>
            {e.detail ? <span className="text-fg-muted break-words">{e.detail}</span> : null}
          </li>
        ))}
      </ul>
    </Card>
  );
}

/**
 * The lines as decided, read-only. A line's decision sits under its own figures — the
 * approved quantity and amount, who pays what, the reason and which stage said so — so the
 * reader never matches a list at the foot of the page back to a row. Amounts are the
 * server's decimal strings and nothing here adds them up.
 */
export function LinesTable({
  lines,
  clinical,
  testId,
}: {
  lines: ClaimLine[];
  clinical: boolean;
  testId: string;
}) {
  const { t } = useTranslation();
  const wide = useMinWidth(768);
  const money = (value: string | null | undefined, currency: string) =>
    value ? formatMoney(value, currency) : '—';
  const decision = (line: ClaimLine) =>
    line.decision ? (
      <div className="grid gap-0.5">
        <span>
          {t(`claims.decision.${line.decision.decision}`)}{' '}
          <Badge tone="neutral">{t(`claims.stage.${line.decision.stage}`)}</Badge>
        </span>
        <span className="text-fg-muted text-xs">
          <CodeLabel vocabulary="decisionReasons" code={line.decision.reasonCode} />
          {line.decision.reasonText ? ` · ${line.decision.reasonText}` : ''}
        </span>
      </div>
    ) : (
      <span className="text-fg-muted">{t('claims.lines.noDecision')}</span>
    );

  if (!wide) {
    return (
      <ol className="grid gap-3" data-testid={testId}>
        {lines.map((line) => (
          <li
            key={line.id}
            className="border-line grid gap-2 rounded-md border p-3 text-sm"
            data-line={line.lineNo}
          >
            <div className="flex items-baseline gap-2">
              <span className="font-mono">{line.lineNo}</span>
              <span className="min-w-0 flex-1">
                <ServiceCell line={line} />
              </span>
              <span className="font-mono">
                {qty(line.quantity)} {t(`units.${line.unitType}`)}
              </span>
            </div>
            {clinical && line.description ? (
              <p className="break-words">{line.description}</p>
            ) : null}
            {clinical ? <SpecialtyDetails line={line} /> : null}
            <dl className="grid grid-cols-[minmax(0,7rem)_minmax(0,1fr)] gap-x-3 gap-y-1">
              <dt className="text-fg-muted">{t('claims.lines.asked')}</dt>
              <dd className="font-mono">{formatMoney(line.lineAmount, line.currencyCode)}</dd>
              <dt className="text-fg-muted">{t('claims.lines.approvedAmount')}</dt>
              <dd className="font-mono">
                {line.decision
                  ? formatMoney(line.decision.approvedAmount, line.currencyCode)
                  : t('claims.lines.unpriced')}
              </dd>
              <dt className="text-fg-muted">{t('claims.lines.payer')}</dt>
              <dd className="font-mono">{money(line.decision?.payerAmount, line.currencyCode)}</dd>
              <dt className="text-fg-muted">{t('claims.lines.member')}</dt>
              <dd className="font-mono">{money(line.decision?.memberAmount, line.currencyCode)}</dd>
            </dl>
            <div className="border-line border-t pt-2">{decision(line)}</div>
          </li>
        ))}
      </ol>
    );
  }

  return (
    <Table data-testid={testId}>
      <THead>
        <TR>
          <TH>{t('claims.lines.line')}</TH>
          <TH>{t('claims.lines.service')}</TH>
          {clinical ? <TH>{t('claims.lines.description')}</TH> : null}
          <TH className="text-right">{t('claims.lines.quantity')}</TH>
          <TH className="text-right">{t('claims.lines.asked')}</TH>
          <TH>{t('claims.lines.decision')}</TH>
          <TH className="text-right">{t('claims.lines.approvedAmount')}</TH>
          <TH className="text-right">{t('claims.lines.payer')}</TH>
          <TH className="text-right">{t('claims.lines.member')}</TH>
        </TR>
      </THead>
      <TBody>
        {lines.map((line) => (
          <TR key={line.id} data-line={line.lineNo}>
            <TD className="font-mono">{line.lineNo}</TD>
            <TD>
              <ServiceCell line={line} />
            </TD>
            {clinical ? (
              <TD className="break-words">
                {line.description ?? '—'}
                <SpecialtyDetails line={line} />
              </TD>
            ) : null}
            <TD className="text-right font-mono">
              {qty(line.quantity)} {t(`units.${line.unitType}`)}
            </TD>
            <TD className="text-right font-mono">
              {formatMoney(line.lineAmount, line.currencyCode)}
            </TD>
            <TD>{decision(line)}</TD>
            <TD className="text-right font-mono">
              {line.decision
                ? formatMoney(line.decision.approvedAmount, line.currencyCode)
                : t('claims.lines.unpriced')}
            </TD>
            <TD className="text-right font-mono">
              {money(line.decision?.payerAmount, line.currencyCode)}
            </TD>
            <TD className="text-right font-mono">
              {money(line.decision?.memberAmount, line.currencyCode)}
            </TD>
          </TR>
        ))}
      </TBody>
    </Table>
  );
}

function DraftLines({
  claim,
  commands,
  busy,
  onSaved,
}: {
  claim: Claim;
  commands: ReturnType<typeof useClaimCommands>;
  busy: boolean;
  onSaved: () => void;
}) {
  const { t } = useTranslation();
  const [lines, setLines] = useState<DraftLine[]>(draftFrom(claim.lines));
  async function save() {
    if (busy || !linesValid(lines)) return;
    try {
      await commands.putLines.mutateAsync({
        rowVersion: claim.rowVersion,
        body: { lines: toNewLines(lines, claim.projection === 'CLINICAL') },
      });
      onSaved();
    } catch {
      // Rendered below.
    }
  }
  return (
    <div className="grid gap-3">
      <fieldset disabled={busy} aria-busy={busy}>
        <LinesEditor
          lines={lines}
          onChange={setLines}
          serviceDate={claim.serviceDateFrom}
          {...(claim.projection === 'FINANCIAL'
            ? {
                fixedServices: claim.lines.map((line) => ({
                  value: line.serviceDefinitionId,
                  label: line.serviceName
                    ? line.serviceCode
                      ? `${line.serviceName} (${line.serviceCode})`
                      : line.serviceName
                    : (line.serviceCode ?? line.serviceDefinitionId),
                  unitType: line.unitType,
                })),
              }
            : {})}
        />
        {claim.projection === 'CLINICAL'
          ? lines.map((line, index) =>
              line.serviceDefinitionId ? (
                <ReportCandidateSelect
                  key={`${index}:${line.serviceDefinitionId}`}
                  scope={{
                    programId: claim.programId,
                    personId: claim.personId,
                    ...(claim.caseId ? { caseId: claim.caseId } : {}),
                    providerOrganizationId: claim.providerOrganizationId,
                    serviceDefinitionId: line.serviceDefinitionId,
                    serviceDate: claim.serviceDateFrom,
                  }}
                  value={line.medicalReportId}
                  onChange={(id) =>
                    setLines((all) =>
                      all.map((item, i) => (i === index ? { ...item, medicalReportId: id } : item)),
                    )
                  }
                  disabled={busy}
                  clinical
                />
              ) : null,
            )
          : null}
      </fieldset>
      <ProblemAlert problem={commands.putLines.error ? problemOf(commands.putLines.error) : null} />
      <div className="flex justify-end">
        <Button
          size="sm"
          loading={commands.putLines.isPending}
          disabled={busy || !linesValid(lines)}
          onClick={() => void save()}
        >
          {t('claims.lines.save')}
        </Button>
      </div>
    </div>
  );
}

/**
 * One claim, from the provider's side. A draft is edited here and submitted; after that
 * every line shows the decision it was given. A returned claim opens a correction: the
 * decided version stands above the draft, line by line, so what changed is visible without
 * a diff. The invoice-readiness panel is the server's answer, blockers and totals alike.
 */
export function ClaimPage() {
  const { t } = useTranslation();
  const tenantId = useTenantId();
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const { claimId } = useParams({ from: '/app/claims/$claimId' });
  const query = useClaim(claimId);
  const personName = usePersonName(query.data?.data.personId);
  const claim = query.data?.data;
  const previousNo =
    claim && claim.status === 'RETURNED' && claim.currentVersionNo > 1
      ? claim.currentVersionNo - 1
      : null;
  const previous = useClaimVersion(claimId, previousNo);
  const versions = useClaimVersions(claimId);
  const decided = claim?.status === 'APPROVED' || claim?.status === 'PARTIALLY_APPROVED';
  const readiness = useReadiness(claimId, Boolean(decided));
  if (query.isPending) {
    return (
      <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
        <Spinner /> {t('common.loading')}
      </div>
    );
  }
  if (query.error || !claim) {
    return (
      <ProblemAlert
        page
        problem={problemOf(query.error)}
        actions={
          <Button size="sm" variant="secondary" onClick={() => void query.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />
    );
  }
  return (
    <ClaimDetail
      key={`${tenantId}:${actorId}:${claim.id}:${claim.caseId ?? ''}:${claim.programId}:${claim.personId}:${claim.providerOrganizationId}:${claim.serviceDateFrom}`}
      claim={claim}
      personName={personName}
      previousNo={previousNo}
      previous={previous}
      versions={versions}
      readiness={readiness}
    />
  );
}

function ClaimDetail({
  claim,
  personName,
  previousNo,
  previous,
  versions,
  readiness,
}: {
  claim: Claim;
  personName: string | null | undefined;
  previousNo: number | null;
  previous: ReturnType<typeof useClaimVersion>;
  versions: ReturnType<typeof useClaimVersions>;
  readiness: ReturnType<typeof useReadiness>;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const canEdit = usePermission('claim.create');
  const canSubmit = usePermission('claim.submit');
  const canCancel = usePermission('claim.cancel');
  const canOpenEarnings = usePermission('claim.read');
  const commands = useClaimCommands(claim.id);
  const busy = Object.values(commands).some((command) => command.isPending);
  const mounted = useRef(true);
  const cancelToken = useRef(0);
  const cancelPending = useRef(false);
  useLayoutEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      cancelToken.current += 1;
    };
  }, []);
  const [opened, setOpened] = useState<{
    rowVersion: number;
    status: Claim['status'];
    projection: Claim['projection'];
  } | null>(null);
  const [reasonCode, setReasonCode] = useState('');
  const clinical = claim.projection === 'CLINICAL';
  const decided = claim.status === 'APPROVED' || claim.status === 'PARTIALLY_APPROVED';
  const editable = (claim.status === 'DRAFT' || claim.status === 'RETURNED') && canEdit;
  const submittable =
    (claim.status === 'DRAFT' || claim.status === 'RETURNED') &&
    canSubmit &&
    claim.lines.length > 0;
  const cancellable =
    canCancel &&
    (claim.status === 'DRAFT' ||
      claim.status === 'RETURNED' ||
      claim.status === 'PENDING_MEDICAL' ||
      claim.status === 'PENDING_FINANCIAL');
  const cancelling =
    opened !== null &&
    opened.rowVersion === claim.rowVersion &&
    opened.status === claim.status &&
    opened.projection === claim.projection &&
    cancellable;
  if (opened && !cancelling) {
    setOpened(null);
    setReasonCode('');
  }

  function closeCancel() {
    cancelToken.current += 1;
    setOpened(null);
    setReasonCode('');
    if (!cancelPending.current) commands.cancel.reset();
  }

  function openCancel() {
    if (!cancellable || busy || cancelPending.current) return;
    commands.cancel.reset();
    setReasonCode('');
    cancelToken.current += 1;
    setOpened({
      rowVersion: claim.rowVersion,
      status: claim.status,
      projection: claim.projection,
    });
  }

  async function submit() {
    if (busy || cancelPending.current || !submittable) return;
    try {
      await commands.submit.mutateAsync({ rowVersion: claim.rowVersion });
      if (mounted.current) toast.notify({ tone: 'success', title: t('claims.toast.submitted') });
    } catch (err) {
      if (mounted.current)
        toast.notify({ tone: 'danger', title: problemOf(err).title || t('problems.UNKNOWN') });
    }
  }
  async function cancel() {
    if (!cancelling || !REASON_CODE.test(reasonCode) || busy || cancelPending.current) return;
    const attempt = cancelToken.current;
    cancelPending.current = true;
    try {
      await commands.cancel.mutateAsync({ rowVersion: claim.rowVersion, reasonCode });
      if (mounted.current && cancelToken.current === attempt) {
        toast.notify({ tone: 'success', title: t('claims.toast.cancelled') });
        closeCancel();
      }
    } catch {
      // The dialog shows the problem.
    } finally {
      cancelPending.current = false;
    }
  }

  return (
    <>
      <PageHeader
        title={claim.reference}
        description={[
          personName === undefined ? '…' : personName,
          `${formatDate(claim.serviceDateFrom)} – ${formatDate(claim.serviceDateTo)}`,
          t('claims.detail.version', { n: claim.currentVersionNo }),
        ]
          .filter(Boolean)
          .join(' · ')}
        breadcrumb={
          <Breadcrumb
            items={[
              { label: t('claims.title'), render: (label) => <Link to="/claims">{label}</Link> },
              { label: claim.reference },
            ]}
          />
        }
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={claimTone(claim.status)} data-testid="claim-status">
              {t(`claims.status.${claim.status}`)}
            </Badge>
            {submittable ? (
              <Button
                size="sm"
                loading={commands.submit.isPending}
                disabled={busy}
                onClick={() => void submit()}
              >
                {t('claims.commands.submit')}
              </Button>
            ) : null}
            {cancellable ? (
              <Button size="sm" variant="secondary" disabled={busy} onClick={openCancel}>
                {t('claims.commands.cancel')}
              </Button>
            ) : null}
            {canEdit && claim.status !== 'DRAFT' && claim.status !== 'RETURNED' ? (
              <Link to="/claims/new" search={{ repeatClaimId: claim.id }}>
                <Button size="sm" variant="secondary" disabled={busy}>
                  {t('claims.repeat.action')}
                </Button>
              </Link>
            ) : null}
          </div>
        }
      />

      <div className="grid gap-4">
        {commands.submit.error ? (
          <div>
            <ProblemAlert problem={problemOf(commands.submit.error)} />
            {problemOf(commands.submit.error).code === 'REQUIRED_TREATMENT_REPORT' && clinical ? (
              <p role="alert" className="text-danger mt-2 text-sm">
                {t('claims.reportPicker.unresolved')}
              </p>
            ) : null}
          </div>
        ) : null}
        <Exceptions items={claim.exceptions} status={claim.status} />

        {claim.status === 'RETURNED' && previousNo ? (
          <Card data-testid="correction">
            <h2 className="text-base font-semibold">{t('claims.returned.title')}</h2>
            <p className="text-fg-muted mt-1 text-sm">
              {t('claims.returned.intro', { prev: previousNo, next: claim.currentVersionNo })}
            </p>
            {claim.returnReasonCode ? (
              <p className="mt-2 text-sm">
                <span className="text-fg-muted">{t('claims.returned.reason')}: </span>
                <span className="font-mono">{claim.returnReasonCode}</span>
              </p>
            ) : null}
            <div className="mt-4 grid min-w-0 gap-4">
              <section aria-labelledby="previous-version" className="min-w-0">
                <h3 id="previous-version" className="mb-2 text-sm font-semibold">
                  {t('claims.returned.previous', { n: previousNo })}
                </h3>
                {previous.isPending ? (
                  <p className="text-fg-muted text-sm">{t('common.loading')}</p>
                ) : previous.data ? (
                  <LinesTable
                    lines={previous.data.lines}
                    clinical={previous.data.projection === 'CLINICAL'}
                    testId="previous-lines"
                  />
                ) : (
                  <ProblemAlert problem={problemOf(previous.error)} />
                )}
              </section>
              <section aria-labelledby="current-version" className="min-w-0">
                <h3 id="current-version" className="mb-2 text-sm font-semibold">
                  {t('claims.returned.current', { n: claim.currentVersionNo })}
                </h3>
                {editable ? (
                  <DraftLines
                    key={`${claim.id}:${claim.rowVersion}:${claim.status}:${claim.projection}`}
                    claim={claim}
                    commands={commands}
                    busy={busy}
                    onSaved={() => {
                      if (mounted.current)
                        toast.notify({ tone: 'success', title: t('claims.lines.saved') });
                    }}
                  />
                ) : (
                  <LinesTable lines={claim.lines} clinical={clinical} testId="claim-lines" />
                )}
              </section>
            </div>
          </Card>
        ) : (
          <Card>
            <h2 className="text-base font-semibold">{t('claims.lines.title')}</h2>
            <p className="text-fg-muted mb-3 mt-1 text-sm">{t('claims.lines.intro')}</p>
            {claim.status === 'DRAFT' && editable ? (
              <DraftLines
                key={`${claim.id}:${claim.rowVersion}:${claim.status}:${claim.projection}`}
                claim={claim}
                commands={commands}
                busy={busy}
                onSaved={() => {
                  if (mounted.current)
                    toast.notify({ tone: 'success', title: t('claims.lines.saved') });
                }}
              />
            ) : claim.lines.length === 0 ? (
              <p className="text-fg-muted text-sm">{t('claims.lines.empty')}</p>
            ) : (
              <LinesTable lines={claim.lines} clinical={clinical} testId="claim-lines" />
            )}
            {/* An approved claim's totals are in the readiness card below. */}
            {decided ? null : <DecidedTotals claim={claim} />}
          </Card>
        )}

        {decided ? (
          <Card data-testid="readiness">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-base font-semibold">{t('claims.readiness.title')}</h2>
              <Button
                size="sm"
                variant="secondary"
                disabled={readiness.isFetching}
                onClick={() => void readiness.refetch()}
              >
                {t('claims.readiness.refresh')}
              </Button>
            </div>
            {readiness.isPending || readiness.isFetching ? (
              <p className="text-fg-muted mt-2 text-sm">{t('common.loading')}</p>
            ) : readiness.error ? (
              <div className="mt-2">
                <ProblemAlert problem={problemOf(readiness.error)} />
                <Button size="sm" variant="secondary" onClick={() => void readiness.refetch()}>
                  {t('common.retry')}
                </Button>
              </div>
            ) : readiness.data ? (
              <>
                <p className="mt-1 text-sm font-medium" data-testid="readiness-verdict">
                  {readiness.data.ready
                    ? t('claims.readiness.ready')
                    : t('claims.readiness.notReady')}
                </p>
                <dl className="mt-3 grid gap-x-6 gap-y-1 text-sm md:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
                  {/* An adjustment written after the decision is why the approved total is not
                      the lines' total; the readiness answer carries both, so both are shown. */}
                  {isZeroDecimal(readiness.data.adjustmentTotal) ? null : (
                    <>
                      <dt className="text-fg-muted">{t('claims.totals.lineTotal')}</dt>
                      <dd className="font-mono" data-testid="readiness-line-total">
                        {formatMoney(readiness.data.lineTotal, readiness.data.currencyCode)}
                      </dd>
                      <dt className="text-fg-muted">{t('claims.totals.adjustment')}</dt>
                      <dd className="font-mono" data-testid="readiness-adjustment">
                        {formatDeduction(
                          readiness.data.adjustmentTotal,
                          readiness.data.currencyCode,
                        )}
                      </dd>
                    </>
                  )}
                  <dt className="text-fg-muted">{t('claims.readiness.approvedTotal')}</dt>
                  <dd className="font-mono">
                    {formatMoney(readiness.data.approvedTotal, readiness.data.currencyCode)}
                  </dd>
                  <dt className="text-fg-muted">{t('claims.readiness.payerTotal')}</dt>
                  <dd className="font-mono">
                    {formatMoney(readiness.data.payerTotal, readiness.data.currencyCode)}
                  </dd>
                  <dt className="text-fg-muted">{t('claims.readiness.memberTotal')}</dt>
                  <dd className="font-mono">
                    {formatMoney(readiness.data.memberTotal, readiness.data.currencyCode)}
                  </dd>
                  <dt className="text-fg-muted">{t('claims.readiness.decided')}</dt>
                  <dd className="font-mono">
                    {readiness.data.decidedLineCount} / {readiness.data.lineCount}
                  </dd>
                </dl>
                {readiness.data.blockers.length > 0 ? (
                  <div className="mt-3">
                    <h3 className="text-sm font-semibold">{t('claims.readiness.blockers')}</h3>
                    <ul className="mt-1 list-disc pl-5 text-sm">
                      {readiness.data.blockers.map((b) => (
                        <li key={b}>{t(`claims.readiness.blocker.${b}`)}</li>
                      ))}
                    </ul>
                  </div>
                ) : null}
              </>
            ) : null}
            {canOpenEarnings ? (
              <div className="mt-4 border-t border-line pt-3">
                <p className="text-fg-muted mb-2 text-sm">{t('claims.readiness.billingHint')}</p>
                <Link
                  to="/billing"
                  search={{ claimId: claim.id }}
                  className="text-primary text-sm underline-offset-4 hover:underline"
                >
                  {t('claims.readiness.openBilling')}
                </Link>
              </div>
            ) : null}
          </Card>
        ) : null}

        {(versions.data?.length ?? 0) > 1 ? (
          <Card>
            <h2 className="text-base font-semibold">{t('claims.versions.title')}</h2>
            <div className="mt-3">
              <Table data-testid="claim-versions">
                <THead>
                  <TR>
                    <TH>{t('claims.versions.columns.version')}</TH>
                    <TH>{t('claims.versions.columns.status')}</TH>
                    <TH>{t('claims.versions.columns.submittedAt')}</TH>
                    <TH>{t('claims.versions.columns.returnedAt')}</TH>
                  </TR>
                </THead>
                <TBody>
                  {versions.data!.map((v) => (
                    <TR key={v.id}>
                      <TD className="font-mono">v{v.versionNo}</TD>
                      <TD>{t(`claims.versions.status.${v.status}`)}</TD>
                      <TD>{v.submittedAt ? formatDateTime(v.submittedAt) : '—'}</TD>
                      <TD>{v.returnedAt ? formatDateTime(v.returnedAt) : '—'}</TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          </Card>
        ) : null}
      </div>

      <Dialog
        open={cancelling}
        onOpenChange={(open) => {
          if (!open) closeCancel();
        }}
        title={t('claims.reasonDialog.cancel')}
        actions={
          <>
            <Button variant="secondary" onClick={closeCancel}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={commands.cancel.isPending}
              disabled={!cancelling || busy || !REASON_CODE.test(reasonCode)}
              onClick={() => void cancel()}
            >
              {t('claims.commands.cancel')}
            </Button>
          </>
        }
      >
        <div className="grid gap-3">
          <FormField
            label={t('claims.reasonDialog.reasonCode')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Input
              name="cancelReasonCode"
              value={reasonCode}
              onChange={(e) => setReasonCode(e.target.value.toUpperCase())}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
            />
          </FormField>
          <ProblemAlert problem={commands.cancel.error ? problemOf(commands.cancel.error) : null} />
        </div>
      </Dialog>
    </>
  );
}
