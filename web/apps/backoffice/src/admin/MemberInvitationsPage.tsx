import { ApiError, randomId, type CreateMemberInvitationRequest } from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Button, Card, Input, PageHeader, ProblemAlert, Select, StepUpDialog } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { memberInvitationCopy } from './memberInvitationCopy';

const verificationMethods = ['IN_PERSON', 'KNOWN_CHANNEL', 'INSTITUTION_PROCESS'] as const;

/** A bounded selector; the server only returns people in the actor's correlated scope. */
export function MemberInvitationsPage() {
  const context = useSession(directoryContextKey);
  return <MemberInvitations key={context} context={context} />;
}

function MemberInvitations({ context }: { context: string }) {
  const ops = useOps();
  const copy = memberInvitationCopy(useTranslation().i18n.language);
  const store = useSessionStore();
  const tenantId = useSession((s) => s.activeTenant?.tenant.id ?? '');
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const stepUp = useStepUp();
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState('AWAITING_APPROVAL');
  const [personId, setPersonId] = useState('');
  const [email, setEmail] = useState('');
  const [method, setMethod] = useState<(typeof verificationMethods)[number]>('IN_PERSON');
  const [reference, setReference] = useState('');
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [pendingCreate, setPendingCreate] = useState<{
    context: string;
    key: string;
    body: CreateMemberInvitationRequest;
  } | null>(null);
  const [cursor, setCursor] = useState<string | undefined>();
  const [previous, setPrevious] = useState<(string | undefined)[]>([]);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const options = useQuery({
    queryKey: ['admin-member-invitations', context, 'options', search],
    queryFn: () => ops.admin.memberInvitationOptions(tenantId, search.trim()),
    enabled: !!tenantId && (search.trim().length === 0 || search.trim().length >= 2),
  });
  const list = useQuery({
    queryKey: ['admin-member-invitations', context, 'list', status, cursor],
    queryFn: () =>
      ops.admin.listMemberInvitations(tenantId, {
        limit: 25,
        ...(status
          ? {
              status: status as
                'AWAITING_APPROVAL' | 'PENDING' | 'ACCEPTED' | 'CANCELLED' | 'EXPIRED',
            }
          : {}),
        ...(cursor ? { cursor } : {}),
      }),
    enabled: !!tenantId,
  });
  const person = options.data?.persons.find((item) => item.personId === personId);

  async function create(event: FormEvent) {
    event.preventDefault();
    if (busy || !tenantId || !options.data?.manualEnabled) return;
    if (!pendingCreate && (!person || !confirmed || !email.trim() || reference.trim().length < 3))
      return;
    const atContext = context;
    const snapshot = pendingCreate ?? {
      context: atContext,
      key: randomId(),
      body: {
        personId: person!.personId,
        expectedPersonVersion: person!.rowVersion,
        recipientEmail: email.trim(),
        deliveryChannel: 'MANUAL' as const,
        verification: { method, reference: reference.trim(), confirmed: true as const },
      },
    };
    if (snapshot.context !== atContext) return;
    setPendingCreate(snapshot);
    setBusy(true);
    setProblem(null);
    try {
      const result = await stepUp.run(() => {
        if (!mounted.current || directoryContextKey(store.getState()) !== atContext)
          throw new Error('Context changed');
        return ops.admin.createMemberInvitation(tenantId, snapshot.body, snapshot.key);
      });
      if (!result || !mounted.current || directoryContextKey(store.getState()) !== atContext)
        return;
      await queryClient.invalidateQueries({
        queryKey: ['admin-member-invitations', atContext, 'list'],
      });
      setPendingCreate(null);
      await navigate({
        to: '/admin/member-invitations/$invitationId',
        params: { invitationId: result.data.invitationId },
      });
    } catch (error) {
      if (mounted.current && directoryContextKey(store.getState()) === atContext) {
        setProblem(problemOf(error));
        const status = error instanceof ApiError ? error.status : 0;
        const code = error instanceof ApiError ? error.problem.code : '';
        if (!(
          status === 0 ||
          status === 408 ||
          status === 429 ||
          status >= 500 ||
          code === 'IDEMPOTENCY_IN_PROGRESS'
        ))
          setPendingCreate(null);
      }
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <section data-testid="member-invitations-page" className="grid gap-5">
      <Link to="/admin/invitations" className="text-primary text-sm underline">
        ← {copy.back}
      </Link>
      <PageHeader title={copy.title} description={copy.intro} />
      <Card className="grid gap-4">
        <h2 className="text-lg font-semibold">{copy.newTitle}</h2>
        <p className="text-sm">{copy.verifyNotice}</p>
        {options.data && !options.data.manualEnabled && <p role="status">{copy.disabled}</p>}
        <form
          className="grid gap-4"
          onSubmit={(event) => void create(event)}
          data-tour="member-invitation-form"
        >
          <label className="grid gap-1 text-sm font-medium">
            {copy.findPerson}
            <Input
              value={search}
              data-tour="member-invitation-person-search"
              onChange={(event) => {
                setSearch(event.target.value);
                setPersonId('');
              }}
              minLength={2}
              maxLength={100}
              autoComplete="off"
              disabled={!!pendingCreate}
            />
          </label>
          <label className="grid gap-1 text-sm font-medium">
            {copy.selectPerson}
            <Select
              value={personId}
              data-tour="member-invitation-person"
              onChange={(event) => setPersonId(event.target.value)}
              placeholder={copy.selectPlaceholder}
              options={(options.data?.persons ?? []).map((item) => ({
                value: item.personId,
                label: item.displayName,
              }))}
              disabled={!!pendingCreate}
            />
          </label>
          {person && (
            <p className="text-sm">{copy.access.replace('{{name}}', person.displayName)}</p>
          )}
          <label className="grid gap-1 text-sm font-medium">
            {copy.email}
            <Input
              type="email"
              data-tour="member-invitation-email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              maxLength={254}
              required
              disabled={!!pendingCreate}
            />
          </label>
          <label className="grid gap-1 text-sm font-medium">
            {copy.method}
            <Select
              value={method}
              data-tour="member-invitation-method"
              onChange={(event) => setMethod(event.target.value as typeof method)}
              options={verificationMethods.map((value, index) => ({
                value,
                label: [copy.inPerson, copy.knownChannel, copy.institutionProcess][index]!,
              }))}
              disabled={!!pendingCreate}
            />
          </label>
          <label className="grid gap-1 text-sm font-medium">
            {copy.reference}
            <Input
              value={reference}
              data-tour="member-invitation-reference"
              onChange={(event) => setReference(event.target.value)}
              minLength={3}
              maxLength={120}
              required
              disabled={!!pendingCreate}
            />
          </label>
          <label className="flex items-start gap-2 text-sm">
            <input
              type="checkbox"
              data-tour="member-invitation-confirm"
              checked={confirmed}
              onChange={(event) => setConfirmed(event.target.checked)}
              disabled={!!pendingCreate}
            />
            {copy.makerConfirm}
          </label>
          <ProblemAlert problem={problem ?? (options.isError ? problemOf(options.error) : null)} />
          <Button
            type="submit"
            data-tour="member-invitation-create"
            loading={busy}
            disabled={
              !options.data?.manualEnabled ||
              (!pendingCreate &&
                (!person || !confirmed || !email.trim() || reference.trim().length < 3))
            }
          >
            {pendingCreate ? copy.retry : copy.create}
          </Button>
          {pendingCreate && (
            <Button
              type="button"
              variant="secondary"
              onClick={() => {
                setPendingCreate(null);
                setProblem(null);
              }}
            >
              {copy.startOver}
            </Button>
          )}
        </form>
      </Card>
      <Card className="grid gap-3">
        <h2 className="text-lg font-semibold">{copy.queue}</h2>
        <Select
          data-tour="member-invitation-status"
          value={status}
          onChange={(event) => {
            setStatus(event.target.value);
            setCursor(undefined);
            setPrevious([]);
          }}
          options={['AWAITING_APPROVAL', 'PENDING', 'ACCEPTED', 'CANCELLED', 'EXPIRED'].map(
            (value) => ({ value, label: copy.state(value) }),
          )}
        />
        {list.isError && <ProblemAlert problem={problemOf(list.error)} />}
        {list.isPending && <p role="status">{copy.loading}</p>}
        <ul className="grid gap-2">
          {list.data?.items.map((item) => (
            <li key={item.invitationId} className="border-line rounded border p-3 text-sm">
              <Link
                data-tour={item.actions?.approve ? 'member-invitation-review-row' : undefined}
                className="text-primary font-medium underline"
                to="/admin/member-invitations/$invitationId"
                params={{ invitationId: item.invitationId }}
              >
                {item.personDisplayName}
              </Link>
              <p>
                {item.maskedRecipient} · {copy.state(item.status)} · {copy.expires}{' '}
                {formatDateTime(item.expiresAt)}
              </p>
              {item.actions?.approve && <span className="text-xs">{copy.review}</span>}
            </li>
          ))}
        </ul>
        {list.data?.items.length === 0 && <p className="text-sm">{copy.empty}</p>}
        <div className="flex gap-2">
          <Button
            variant="secondary"
            disabled={previous.length === 0}
            onClick={() => {
              setCursor(previous.at(-1));
              setPrevious((old) => old.slice(0, -1));
            }}
          >
            {copy.previous}
          </Button>
          <Button
            variant="secondary"
            disabled={!list.data?.nextCursor}
            onClick={() => {
              setPrevious((old) => [...old, cursor]);
              setCursor(list.data?.nextCursor ?? undefined);
            }}
          >
            {copy.next}
          </Button>
        </div>
      </Card>
      <StepUpDialog
        open={stepUp.required}
        action={copy.create}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
