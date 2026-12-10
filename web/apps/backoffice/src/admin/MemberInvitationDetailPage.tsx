import { randomId } from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Button, Card, Input, PageHeader, ProblemAlert, Select, StepUpDialog } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useParams } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { memberInvitationCopy } from './memberInvitationCopy';

export function MemberInvitationDetailPage() {
  const { invitationId } = useParams({ from: '/app/admin/member-invitations/$invitationId' });
  const context = useSession(directoryContextKey);
  return (
    <MemberInvitationDetail
      key={`${context}:${invitationId}`}
      invitationId={invitationId}
      context={context}
    />
  );
}

function MemberInvitationDetail({
  invitationId,
  context,
}: {
  invitationId: string;
  context: string;
}) {
  const ops = useOps();
  const copy = memberInvitationCopy(useTranslation().i18n.language);
  const store = useSessionStore();
  const tenantId = useSession((s) => s.activeTenant?.tenant.id ?? '');
  const queryClient = useQueryClient();
  const stepUp = useStepUp();
  const [method, setMethod] = useState<'IN_PERSON' | 'KNOWN_CHANNEL' | 'INSTITUTION_PROCESS'>(
    'IN_PERSON',
  );
  const [reference, setReference] = useState('');
  const [confirmed, setConfirmed] = useState(false);
  const [proof, setProof] = useState<{ code: string; expiresAt: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [copied, setCopied] = useState(false);
  const [copyFailed, setCopyFailed] = useState(false);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const current = () => mounted.current && directoryContextKey(store.getState()) === context;
  const detail = useQuery({
    queryKey: ['admin-member-invitations', context, 'detail', invitationId],
    queryFn: () => ops.admin.getMemberInvitation(tenantId, invitationId),
    enabled: !!tenantId,
  });
  const item = detail.data?.data;

  async function command(kind: 'approve' | 'handoff' | 'cancel') {
    if (busy || !item || !detail.data?.etag) return;
    const atContext = context;
    const etag = detail.data.etag;
    const key = randomId();
    setBusy(true);
    setProblem(null);
    setProof(null);
    setCopied(false);
    setCopyFailed(false);
    try {
      const result = await stepUp.run(async () => {
        if (!current()) throw new Error('Context changed');
        if (kind === 'approve')
          return ops.admin.approveMemberInvitation(
            tenantId,
            invitationId,
            { verification: { method, reference: reference.trim(), confirmed: true } },
            etag,
            key,
          );
        if (kind === 'handoff')
          return ops.admin.handoffMemberInvitation(tenantId, invitationId, etag, key);
        return ops.admin.cancelMemberInvitation(tenantId, invitationId, etag, key);
      });
      if (!result || !current()) return;
      if (kind === 'handoff' && 'code' in result.data) {
        setProof({ code: result.data.code, expiresAt: result.data.expiresAt });
      }
      setReference('');
      setConfirmed(false);
      await queryClient.invalidateQueries({ queryKey: ['admin-member-invitations', atContext] });
    } catch (error) {
      if (current()) setProblem(problemOf(error));
    } finally {
      if (current()) setBusy(false);
    }
  }

  async function copyProof() {
    if (!proof) return;
    try {
      await navigator.clipboard.writeText(proof.code);
      if (!current()) return;
      setCopied(true);
      setCopyFailed(false);
    } catch {
      if (!current()) return;
      setCopied(false);
      setCopyFailed(true);
    }
  }

  return (
    <section data-testid="member-invitation-detail" className="grid gap-5">
      <Link to="/admin/member-invitations" className="text-primary text-sm underline">
        ← {copy.title}
      </Link>
      {detail.isPending ? (
        <p role="status">{copy.detailLoading}</p>
      ) : detail.isError ? (
        <ProblemAlert problem={problemOf(detail.error)} />
      ) : !item ? null : (
        <>
          <PageHeader title={item.personDisplayName} description={copy.detailIntro} />
          <Card className="grid gap-2 text-sm" data-tour="member-invitation-facts">
            <p>
              <strong>{copy.person}:</strong> {item.personDisplayName}
            </p>
            <p>
              <strong>{copy.recipient}:</strong>{' '}
              {'recipientEmail' in item && typeof item.recipientEmail === 'string'
                ? item.recipientEmail
                : item.maskedRecipient}
            </p>
            <p>
              <strong>{copy.status}:</strong> {copy.state(item.status)}
            </p>
            <p>
              <strong>{copy.delivery}:</strong> {copy.manual} · {copy.state(item.deliveryStatus)}
            </p>
            <p>
              <strong>{copy.expires}:</strong> {formatDateTime(item.expiresAt)}
            </p>
            <p>{copy.accessDetail}</p>
          </Card>
          {item.actions?.approve && (
            <Card className="grid gap-3">
              <h2 className="font-semibold">{copy.approval}</h2>
              <p className="text-sm">{copy.approvalNotice}</p>
              <Select
                data-tour="member-invitation-review-method"
                value={method}
                onChange={(event) => setMethod(event.target.value as typeof method)}
                options={[
                  { value: 'IN_PERSON', label: copy.inPerson },
                  { value: 'KNOWN_CHANNEL', label: copy.knownChannel },
                  { value: 'INSTITUTION_PROCESS', label: copy.institutionProcess },
                ]}
              />
              <label className="grid gap-1 text-sm">
                {copy.reference}
                <Input
                  data-tour="member-invitation-review-reference"
                  value={reference}
                  onChange={(event) => setReference(event.target.value)}
                  minLength={3}
                  maxLength={120}
                />
              </label>
              <label className="flex gap-2 text-sm">
                <input
                  type="checkbox"
                  data-tour="member-invitation-review-confirm"
                  checked={confirmed}
                  onChange={(event) => setConfirmed(event.target.checked)}
                />
                {copy.checkerConfirm}
              </label>
              <Button
                data-tour="member-invitation-approve"
                loading={busy}
                disabled={!confirmed || reference.trim().length < 3}
                onClick={() => void command('approve')}
              >
                {copy.approve}
              </Button>
            </Card>
          )}
          {item.actions?.handoff && (
            <Card className="grid gap-3">
              <h2 className="font-semibold">{copy.handoff}</h2>
              <p className="text-sm">{copy.handoffNotice}</p>
              <Button loading={busy} onClick={() => void command('handoff')}>
                {copy.reveal}
              </Button>
              {proof && (
                <div role="status" className="border-line grid gap-2 rounded border p-3">
                  <p className="text-sm">{copy.proofNotice}</p>
                  <code className="break-all text-sm" data-testid="member-invitation-proof">
                    {proof.code}
                  </code>
                  <p className="text-sm">
                    {copy.expires} {formatDateTime(proof.expiresAt)}
                  </p>
                  <Button variant="secondary" onClick={() => void copyProof()}>
                    {copied ? copy.copied : copy.copy}
                  </Button>
                  {copyFailed && <p role="alert">{copy.copyFailed}</p>}
                  <Button variant="secondary" onClick={() => setProof(null)}>
                    {copy.clear}
                  </Button>
                </div>
              )}
            </Card>
          )}
          {item.actions?.cancel && (
            <Button variant="danger" loading={busy} onClick={() => void command('cancel')}>
              {copy.cancel}
            </Button>
          )}
          <ProblemAlert problem={problem} />
        </>
      )}
      <StepUpDialog
        open={stepUp.required}
        action={copy.title}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
