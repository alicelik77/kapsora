import type { ClaimLine, NewClaimLine } from '@kapsora/api-client';
import { useId, useState } from 'react';
import { usePermission, useTenantId } from '@kapsora/auth';
import { useQuery } from '@tanstack/react-query';
import { claimDecimal, validClaimDecimal } from './numbers';
import { useTranslation } from '@kapsora/i18n';
import { Button, Input, Select, TBody, TD, TH, THead, TR, Table, useMinWidth } from '@kapsora/ui';

import { useProviderOrganizationId, useServiceDefinitions } from '../queries';
import { useOps } from '../services';

export interface DraftLine {
  serviceDefinitionId: string;
  unitType: string;
  quantity: string;
  lineAmount: string;
  description: string;
  medicalReportId: string;
  specialtyKind: '' | 'DEVICE' | 'SURGERY';
  barcode: string;
  codeSystemCode: string;
  codeSystemVersion: string;
  operatorPractitionerId: string;
  anesthetistPractitionerId: string;
  operatingRoomServiceDefinitionId: string;
  specialCircumstanceCodeSystemId: string;
  specialCircumstanceCodes: string;
}

export function draftFrom(lines: ClaimLine[]): DraftLine[] {
  return lines.map((l) => ({
    serviceDefinitionId: l.serviceDefinitionId,
    unitType: l.unitType,
    quantity: l.quantity,
    lineAmount: l.lineAmount,
    description: l.description ?? '',
    medicalReportId: l.medicalReportId ?? '',
    specialtyKind: l.deviceItem ? 'DEVICE' : l.surgery ? 'SURGERY' : '',
    barcode: l.deviceItem?.barcode ?? '',
    codeSystemCode: l.deviceItem?.codeSystemCode ?? '',
    codeSystemVersion: l.deviceItem?.codeSystemVersion ?? '',
    operatorPractitionerId: l.surgery?.operatorPractitionerId ?? '',
    anesthetistPractitionerId: l.surgery?.anesthetistPractitionerId ?? '',
    operatingRoomServiceDefinitionId: l.surgery?.operatingRoomServiceDefinitionId ?? '',
    specialCircumstanceCodeSystemId: l.surgery?.specialCircumstanceCodeSystemId ?? '',
    specialCircumstanceCodes: l.surgery?.specialCircumstanceCodes.join(', ') ?? '',
  }));
}

export function emptyLine(): DraftLine {
  return {
    serviceDefinitionId: '',
    unitType: 'SESSION',
    quantity: '1',
    lineAmount: '',
    description: '',
    medicalReportId: '',
    specialtyKind: '',
    barcode: '',
    codeSystemCode: '',
    codeSystemVersion: '',
    operatorPractitionerId: '',
    anesthetistPractitionerId: '',
    operatingRoomServiceDefinitionId: '',
    specialCircumstanceCodeSystemId: '',
    specialCircumstanceCodes: '',
  };
}

export function toNewLines(lines: DraftLine[], includeClinicalReport = true): NewClaimLine[] {
  return lines.map((l, index) => ({
    lineNo: index + 1,
    serviceDefinitionId: l.serviceDefinitionId,
    unitType: l.unitType,
    quantity: claimDecimal(l.quantity),
    lineAmount: claimDecimal(l.lineAmount),
    currencyCode: 'TRY',
    description: l.description.trim() ? l.description.trim() : null,
    ...(includeClinicalReport ? { medicalReportId: l.medicalReportId || null } : {}),
    ...(l.specialtyKind === 'DEVICE'
      ? {
          deviceItem: {
            barcode: l.barcode,
            codeSystemCode: l.codeSystemCode,
            codeSystemVersion: l.codeSystemVersion,
          },
        }
      : {}),
    ...(l.specialtyKind === 'SURGERY'
      ? {
          surgery: {
            operatorPractitionerId: l.operatorPractitionerId,
            anesthetistPractitionerId: l.anesthetistPractitionerId || null,
            operatingRoomServiceDefinitionId: l.operatingRoomServiceDefinitionId || null,
            specialCircumstanceCodeSystemId: l.specialCircumstanceCodeSystemId || null,
            specialCircumstanceCodes: l.specialCircumstanceCodes
              .split(',')
              .map((c) => c.trim())
              .filter(Boolean),
          },
        }
      : {}),
  }));
}

export function linesValid(lines: DraftLine[]): boolean {
  return (
    lines.length > 0 &&
    lines.every(
      (l) =>
        l.serviceDefinitionId !== '' &&
        validClaimDecimal(l.quantity, true) &&
        validClaimDecimal(l.lineAmount) &&
        (l.specialtyKind !== 'DEVICE' ||
          (l.barcode.length > 0 &&
            l.barcode.length <= 64 &&
            l.codeSystemCode.length > 0 &&
            l.codeSystemVersion.length > 0)) &&
        (l.specialtyKind !== 'SURGERY' ||
          (validUuid(l.operatorPractitionerId) &&
            (!l.anesthetistPractitionerId || validUuid(l.anesthetistPractitionerId)) &&
            (!l.operatingRoomServiceDefinitionId ||
              validUuid(l.operatingRoomServiceDefinitionId)) &&
            (!l.specialCircumstanceCodes.trim() || validUuid(l.specialCircumstanceCodeSystemId)))),
    )
  );
}

const validUuid = (value: string) =>
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value);

function CriterionChoices({
  systemId,
  serviceDate,
  selected,
  onChange,
}: {
  systemId: string;
  serviceDate: string;
  selected: string[];
  onChange: (codes: string[]) => void;
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const tenantId = useTenantId();
  const ops = useOps();
  const values = useQuery({
    queryKey: ['claim-specialty', tenantId, 'criteria', systemId, serviceDate, search],
    queryFn: () =>
      ops.catalog.listCodeValues(tenantId, systemId, { asOf: serviceDate, q: search, limit: 100 }),
    enabled: Boolean(systemId) && Boolean(serviceDate),
  });
  if (!systemId)
    return <p className="text-fg-muted text-xs">{t('claims.specialty.selectCriteriaSystem')}</p>;
  return (
    <div className="grid gap-2">
      <Input
        aria-label={t('claims.specialty.searchCriteria')}
        placeholder={t('claims.specialty.searchCriteria')}
        value={search}
        onChange={(e) => setSearch(e.target.value)}
      />
      <div className="max-h-40 overflow-auto rounded border p-2">
        {(values.data?.items ?? []).map((value) => (
          <label key={value.id} className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={selected.includes(value.code)}
              onChange={(e) =>
                onChange(
                  e.target.checked
                    ? [...selected, value.code]
                    : selected.filter((c) => c !== value.code),
                )
              }
            />
            <span>
              {value.display} <span className="font-mono text-xs">({value.code})</span>
            </span>
          </label>
        ))}
        {values.data?.items.length === 0 ? (
          <p className="text-fg-muted text-xs">{t('claims.specialty.noCriteria')}</p>
        ) : null}
      </div>
    </div>
  );
}

/**
 * The claim's lines, edited in place: the service, what was done, how many, and what the
 * provider asks for it — in the same column order the decided table reads in, so a draft
 * beside a decided version lines up. No price is computed or shown here — the contract
 * price, the plan's share and the member's share are the server's answer on submit, and a
 * draft that showed a figure would be showing a guess. From `md` up it is a table; below,
 * one block per line, every field labelled.
 */
export function LinesEditor({
  lines,
  onChange,
  fixedServices,
  serviceDate = '',
}: {
  lines: DraftLine[];
  onChange: (lines: DraftLine[]) => void;
  fixedServices?: { value: string; label: string; unitType: string }[];
  serviceDate?: string;
}) {
  const { t } = useTranslation();
  const errorPrefix = useId();
  const options = useServiceDefinitions(fixedServices === undefined);
  const canClinical = usePermission('health.clinical.read');
  const canCatalog = usePermission('catalog.read');
  const canProviderRead = usePermission('provider.read');
  const tenantId = useTenantId();
  const providerOrganizationId = useProviderOrganizationId();
  const ops = useOps();
  const systems = useQuery({
    queryKey: ['claim-specialty', tenantId, 'code-systems'],
    queryFn: () => ops.catalog.listCodeSystems(tenantId, { status: 'ACTIVE', limit: 200 }),
    enabled: canClinical && canCatalog && fixedServices === undefined,
  });
  const profiles = useQuery({
    queryKey: ['claim-specialty', tenantId, 'providers', providerOrganizationId],
    queryFn: () => ops.providers.list(tenantId, { status: 'ACTIVE', limit: 200 }),
    enabled:
      canClinical &&
      canProviderRead &&
      Boolean(providerOrganizationId) &&
      fixedServices === undefined,
  });
  const profileId =
    profiles.data?.items.find((p) => p.tenantOrganizationId === providerOrganizationId)?.id ?? '';
  const practitioners = useQuery({
    queryKey: ['claim-specialty', tenantId, 'practitioners', profileId],
    queryFn: () =>
      ops.providers.listPractitioners(tenantId, profileId, { status: 'ACTIVE', limit: 200 }),
    enabled: canClinical && canProviderRead && Boolean(profileId) && fixedServices === undefined,
  });
  const systemOptions = (systems.data?.items ?? []).map((s) => ({
    value: s.id,
    label: `${s.name} · ${s.code}/${s.version}`,
  }));
  const practitionerOptions = (practitioners.data?.items ?? []).map((p) => ({
    value: p.id,
    label: p.fullName,
  }));
  const wide = useMinWidth(768);
  const update = (index: number, patch: Partial<DraftLine>) =>
    onChange(lines.map((l, i) => (i === index ? { ...l, ...patch } : l)));
  const pickService = (index: number, id: string) => {
    const picked = options.data?.find((o) => o.value === id);
    update(index, {
      serviceDefinitionId: id,
      medicalReportId: '',
      ...(picked?.unitType ? { unitType: picked.unitType } : {}),
    });
  };
  const serviceOptions = (fixedServices ?? options.data ?? []).map((o) => ({
    value: o.value,
    label: o.label,
  }));

  const controls = (line: DraftLine, index: number) => ({
    service: (
      <Select
        name={`lines.${index}.serviceDefinitionId`}
        aria-label={t('claims.lines.service')}
        disabled={fixedServices !== undefined}
        value={line.serviceDefinitionId}
        onChange={(e) => pickService(index, e.target.value)}
        placeholder={t('common.none')}
        options={serviceOptions}
      />
    ),
    description: (
      <Input
        name={`lines.${index}.description`}
        aria-label={t('claims.lines.description')}
        value={line.description}
        onChange={(e) => update(index, { description: e.target.value })}
      />
    ),
    quantity: (
      <div className="grid justify-items-end gap-1">
        <Input
          name={`lines.${index}.quantity`}
          aria-label={t('claims.lines.quantity')}
          value={line.quantity}
          onChange={(e) => update(index, { quantity: e.target.value })}
          aria-invalid={!validClaimDecimal(line.quantity, true) || undefined}
          aria-describedby={
            !validClaimDecimal(line.quantity, true) ? `${errorPrefix}-${index}-quantity` : undefined
          }
          inputMode="decimal"
          className="w-24 text-right font-mono"
        />
        {!validClaimDecimal(line.quantity, true) ? (
          <p
            id={`${errorPrefix}-${index}-quantity`}
            role="alert"
            className="text-danger max-w-48 text-xs"
          >
            {t('claims.handoff.quantityError')}
          </p>
        ) : null}
      </div>
    ),
    asked: (
      <div className="grid justify-items-end gap-1">
        <Input
          name={`lines.${index}.lineAmount`}
          aria-label={t('claims.lines.asked')}
          value={line.lineAmount}
          onChange={(e) => update(index, { lineAmount: e.target.value })}
          aria-invalid={!validClaimDecimal(line.lineAmount) || undefined}
          aria-describedby={
            !validClaimDecimal(line.lineAmount) ? `${errorPrefix}-${index}-lineAmount` : undefined
          }
          inputMode="decimal"
          className="w-32 text-right font-mono"
        />
        {!validClaimDecimal(line.lineAmount) ? (
          <p
            id={`${errorPrefix}-${index}-lineAmount`}
            role="alert"
            className="text-danger max-w-48 text-xs"
          >
            {t('claims.handoff.amountError')}
          </p>
        ) : null}
      </div>
    ),
    remove: (
      <Button
        size="sm"
        variant="ghost"
        onClick={() => onChange(lines.filter((_, i) => i !== index))}
      >
        {t('claims.lines.remove')}
      </Button>
    ),
  });

  return (
    <div className="grid gap-3">
      {lines.length === 0 ? (
        <p className="text-fg-muted text-sm">{t('claims.lines.empty')}</p>
      ) : wide ? (
        <Table data-testid="claim-lines-editor">
          <THead>
            <TR>
              <TH>{t('claims.lines.line')}</TH>
              <TH>{t('claims.lines.service')}</TH>
              {fixedServices === undefined ? <TH>{t('claims.lines.description')}</TH> : null}
              <TH className="text-right">{t('claims.lines.quantity')}</TH>
              <TH className="text-right">{t('claims.lines.asked')}</TH>
              {fixedServices === undefined ? (
                <TH>
                  <span className="sr-only">{t('common.actions')}</span>
                </TH>
              ) : null}
            </TR>
          </THead>
          <TBody>
            {lines.map((line, index) => {
              const c = controls(line, index);
              return (
                <TR key={index}>
                  <TD className="font-mono">{index + 1}</TD>
                  <TD>{c.service}</TD>
                  {fixedServices === undefined ? <TD>{c.description}</TD> : null}
                  <TD>
                    <div className="flex items-center justify-end gap-2">
                      {c.quantity}
                      <span className="text-fg-muted text-xs">{t(`units.${line.unitType}`)}</span>
                    </div>
                  </TD>
                  <TD>{c.asked}</TD>
                  {fixedServices === undefined ? <TD>{c.remove}</TD> : null}
                </TR>
              );
            })}
          </TBody>
        </Table>
      ) : (
        <ol className="grid gap-3" data-testid="claim-lines-editor">
          {lines.map((line, index) => {
            const c = controls(line, index);
            return (
              <li key={index} className="border-line grid gap-2 rounded-md border p-3">
                <div className="flex items-center justify-between">
                  <span className="font-mono text-sm">{index + 1}</span>
                  {fixedServices === undefined ? c.remove : null}
                </div>
                <label className="grid gap-1 text-xs">
                  <span className="text-fg-muted">{t('claims.lines.service')}</span>
                  {c.service}
                </label>
                {fixedServices === undefined ? (
                  <label className="grid gap-1 text-xs">
                    <span className="text-fg-muted">{t('claims.lines.description')}</span>
                    {c.description}
                  </label>
                ) : null}
                <div className="grid grid-cols-2 gap-2">
                  <label className="grid gap-1 text-xs">
                    <span className="text-fg-muted">
                      {t('claims.lines.quantity')} · {t(`units.${line.unitType}`)}
                    </span>
                    {c.quantity}
                  </label>
                  <label className="grid gap-1 text-xs">
                    <span className="text-fg-muted">{t('claims.lines.asked')}</span>
                    {c.asked}
                  </label>
                </div>
              </li>
            );
          })}
        </ol>
      )}
      {fixedServices === undefined && canClinical
        ? lines.map((line, index) => (
            <fieldset
              key={`specialty-${index}`}
              className="border-line grid gap-2 rounded-md border p-3"
            >
              <legend className="px-1 text-sm">
                {t('claims.specialty.title', { n: index + 1 })}
              </legend>
              <Select
                aria-label={t('claims.specialty.kind')}
                value={line.specialtyKind}
                onChange={(e) =>
                  update(index, { specialtyKind: e.target.value as DraftLine['specialtyKind'] })
                }
                options={[
                  { value: '', label: t('claims.specialty.none') },
                  { value: 'DEVICE', label: t('claims.specialty.device') },
                  { value: 'SURGERY', label: t('claims.specialty.surgery') },
                ]}
              />
              {line.specialtyKind === 'DEVICE' ? (
                <div className="grid gap-2 sm:grid-cols-3">
                  <Input
                    aria-label={t('claims.specialty.barcode')}
                    placeholder={t('claims.specialty.barcode')}
                    value={line.barcode}
                    maxLength={64}
                    onChange={(e) => update(index, { barcode: e.target.value })}
                  />
                  <Select
                    aria-label={t('claims.specialty.codeSystemCode')}
                    value={
                      systems.data?.items.find(
                        (s) =>
                          s.code === line.codeSystemCode && s.version === line.codeSystemVersion,
                      )?.id ?? ''
                    }
                    onChange={(e) => {
                      const system = systems.data?.items.find((s) => s.id === e.target.value);
                      update(index, {
                        codeSystemCode: system?.code ?? '',
                        codeSystemVersion: system?.version ?? '',
                      });
                    }}
                    options={systemOptions}
                    placeholder={t('claims.specialty.codeSystemCode')}
                  />
                </div>
              ) : null}
              {line.specialtyKind === 'SURGERY' ? (
                <div className="grid gap-2 sm:grid-cols-2">
                  <Select
                    aria-label={t('claims.specialty.operator')}
                    placeholder={t('claims.specialty.operator')}
                    value={line.operatorPractitionerId}
                    options={practitionerOptions}
                    onChange={(e) => update(index, { operatorPractitionerId: e.target.value })}
                  />
                  <Select
                    aria-label={t('claims.specialty.anesthetist')}
                    placeholder={t('claims.specialty.anesthetist')}
                    value={line.anesthetistPractitionerId}
                    options={practitionerOptions}
                    onChange={(e) => update(index, { anesthetistPractitionerId: e.target.value })}
                  />
                  <Select
                    aria-label={t('claims.specialty.room')}
                    placeholder={t('claims.specialty.room')}
                    value={line.operatingRoomServiceDefinitionId}
                    options={serviceOptions}
                    onChange={(e) =>
                      update(index, { operatingRoomServiceDefinitionId: e.target.value })
                    }
                  />
                  <Select
                    aria-label={t('claims.specialty.criteriaSystem')}
                    placeholder={t('claims.specialty.criteriaSystem')}
                    value={line.specialCircumstanceCodeSystemId}
                    options={systemOptions}
                    onChange={(e) =>
                      update(index, { specialCircumstanceCodeSystemId: e.target.value })
                    }
                  />
                  <CriterionChoices
                    systemId={line.specialCircumstanceCodeSystemId}
                    serviceDate={serviceDate}
                    selected={line.specialCircumstanceCodes
                      .split(',')
                      .map((c) => c.trim())
                      .filter(Boolean)}
                    onChange={(codes) =>
                      update(index, { specialCircumstanceCodes: codes.join(', ') })
                    }
                  />
                  <p className="text-fg-muted text-xs">{t('claims.specialty.pricingHint')}</p>
                </div>
              ) : null}
            </fieldset>
          ))
        : null}
      <p className="text-fg-muted text-sm">{t('claims.lines.askedHint')}</p>
      {fixedServices === undefined ? (
        <div>
          <Button variant="secondary" size="sm" onClick={() => onChange([...lines, emptyLine()])}>
            {t('claims.lines.add')}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
