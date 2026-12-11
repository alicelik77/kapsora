import { randomId, type CreateProgramRequest } from '@kapsora/api-client';
import { useTenantId } from '@kapsora/auth';
import { fieldErrorMessage, useTranslation } from '@kapsora/i18n';
import {
  Button,
  Card,
  FormField,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  useToast,
} from '@kapsora/ui';
import { zodResolver } from '@hookform/resolvers/zod';
import { useNavigate } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { useForm } from 'react-hook-form';

import { useOrganizationList } from '../organizations/queries';
import { parseIssueMessage, problemOf } from '../problems';
import { useCreateProgram, useProgramTypes } from './queries';
import { emptyProgramForm, programFormSchema, type ProgramFormValues } from './schema';

/**
 * A new program. It starts in DRAFT: nothing is enrolled and nothing is granted until a
 * plan under it has a published version, so creating one is safe and reversible.
 */
export function ProgramCreatePage() {
  const tenantId = useTenantId();
  return <ProgramCreateForm key={tenantId} />;
}

function ProgramCreateForm() {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const create = useCreateProgram();
  const programTypes = useProgramTypes();
  const sponsors = useOrganizationList({ role: 'SPONSOR', limit: 100 });
  const payers = useOrganizationList({ role: 'PAYER', limit: 100 });
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const active = useRef(true);
  // One key per attempt at this form, so a retry after a network hiccup cannot double-create.
  const [idempotencyKey, setIdempotencyKey] = useState(randomId);

  const form = useForm<ProgramFormValues>({
    resolver: zodResolver(programFormSchema),
    defaultValues: emptyProgramForm,
    mode: 'onBlur',
  });
  const selectedType = form.watch('programType');
  const typesReady =
    programTypes.isSuccess && !programTypes.isFetching && programTypes.data.length > 0;
  const typeIsActive = typesReady && programTypes.data.some((type) => type.code === selectedType);

  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  useEffect(() => {
    if (
      programTypes.isSuccess &&
      !programTypes.isFetching &&
      selectedType &&
      !programTypes.data.some((type) => type.code === selectedType)
    ) {
      form.setValue('programType', '');
    }
  }, [form, programTypes.data, programTypes.isFetching, programTypes.isSuccess, selectedType]);

  function message(error: { message?: string } | undefined): string | undefined {
    if (!error?.message) return undefined;
    const { code, params } = parseIssueMessage(error.message);
    return fieldErrorMessage(t, code, undefined, params);
  }

  async function submit(values: ProgramFormValues) {
    if (!typesReady || !programTypes.data.some((type) => type.code === values.programType)) return;
    setProblem(null);
    const body: CreateProgramRequest = {
      code: values.code,
      name: values.name,
      programType: values.programType,
      sponsorOrganizationId: values.sponsorOrganizationId,
      payerOrganizationId: values.payerOrganizationId,
      ...(values.validFrom !== '' ? { validFrom: values.validFrom } : {}),
      ...(values.validTo !== '' ? { validTo: values.validTo } : {}),
    };
    try {
      const created = await create.mutateAsync({ body, idempotencyKey });
      if (!active.current) return;
      toast.notify({ tone: 'success', title: t('programs.created') });
      await navigate({ to: '/programs/$programId', params: { programId: created.data.id } });
    } catch (err) {
      if (!active.current) return;
      setProblem(problemOf(err));
      setIdempotencyKey(randomId());
    }
  }

  return (
    <>
      <PageHeader title={t('programs.createTitle')} />
      <Card>
        <form onSubmit={form.handleSubmit(submit)} className="grid gap-4" noValidate>
          <ProblemAlert problem={problem} />
          <ProblemAlert
            problem={programTypes.isError ? problemOf(programTypes.error) : null}
            actions={
              programTypes.isError ? (
                <Button variant="secondary" onClick={() => void programTypes.refetch()}>
                  {t('programs.retryTypes')}
                </Button>
              ) : undefined
            }
          />
          <div className="grid gap-4 md:grid-cols-2">
            <FormField
              label={t('programs.fields.code')}
              required
              requiredLabel={t('common.requiredMark')}
              error={message(form.formState.errors.code)}
            >
              <Input {...form.register('code')} autoComplete="off" className="font-mono" />
            </FormField>
            <FormField
              label={t('programs.fields.name')}
              required
              requiredLabel={t('common.requiredMark')}
              error={message(form.formState.errors.name)}
            >
              <Input {...form.register('name')} />
            </FormField>
            <FormField
              label={t('programs.fields.programType')}
              required
              requiredLabel={t('common.requiredMark')}
              error={message(form.formState.errors.programType)}
            >
              <Select
                {...form.register('programType')}
                disabled={!typesReady}
                placeholder={
                  programTypes.isPending || programTypes.isFetching
                    ? t('programs.typesLoading')
                    : t('programs.selectType')
                }
                options={(typesReady ? programTypes.data : []).map((type) => ({
                  value: type.code,
                  label: t(`programs.types.${type.code}`, { defaultValue: type.displayName }),
                }))}
              />
            </FormField>
            {programTypes.isSuccess && programTypes.data.length === 0 ? (
              <p className="text-sm text-fg-muted">{t('programs.noActiveTypes')}</p>
            ) : null}
            <FormField
              label={t('programs.fields.sponsorOrganization')}
              required
              requiredLabel={t('common.requiredMark')}
              error={message(form.formState.errors.sponsorOrganizationId)}
            >
              <Select
                {...form.register('sponsorOrganizationId')}
                placeholder={t('common.none')}
                options={(sponsors.data?.items ?? []).map((organization) => ({
                  value: organization.id,
                  label: organization.displayName,
                }))}
              />
            </FormField>
            <FormField
              label={t('programs.fields.payerOrganization')}
              required
              requiredLabel={t('common.requiredMark')}
              error={message(form.formState.errors.payerOrganizationId)}
            >
              <Select
                {...form.register('payerOrganizationId')}
                placeholder={t('common.none')}
                options={(payers.data?.items ?? []).map((organization) => ({
                  value: organization.id,
                  label: organization.displayName,
                }))}
              />
            </FormField>
            <FormField
              label={t('programs.fields.validFrom')}
              error={message(form.formState.errors.validFrom)}
            >
              <Input {...form.register('validFrom')} type="date" />
            </FormField>
            <FormField
              label={t('programs.fields.validTo')}
              error={message(form.formState.errors.validTo)}
            >
              <Input {...form.register('validTo')} type="date" />
            </FormField>
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => void navigate({ to: '/programs' })}>
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              loading={create.isPending}
              disabled={!typeIsActive || create.isPending}
            >
              {t('common.save')}
            </Button>
          </div>
        </form>
      </Card>
    </>
  );
}
