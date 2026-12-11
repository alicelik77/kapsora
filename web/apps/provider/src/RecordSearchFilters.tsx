import type { RecordCreatorOptionPage } from '@kapsora/api-client';
import { useTranslation } from '@kapsora/i18n';
import { Button, FormField, Select } from '@kapsora/ui';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useState } from 'react';

export interface RecordFilters {
  createdDateFrom?: string;
  createdDateTo?: string;
  creatorId?: string;
}

export function activeRecordFilters(value: RecordFilters): RecordFilters {
  return Object.fromEntries(Object.entries(value).filter(([, item]) => item)) as RecordFilters;
}

export function RecordSearchFilters({
  value,
  onChange,
  scope,
  kind,
  load,
}: {
  value: RecordFilters;
  onChange: (next: RecordFilters) => void;
  scope: string;
  kind: string;
  load: (q: string, cursor?: string) => Promise<RecordCreatorOptionPage>;
}) {
  const { i18n } = useTranslation();
  const tr = i18n.language.startsWith('tr');
  const [q, setQ] = useState('');
  const [selected, setSelected] = useState<{ actorId: string; displayName: string } | null>(null);
  const creators = useInfiniteQuery({
    queryKey: ['record-creators', kind, scope, q],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => load(q.trim(), pageParam),
    getNextPageParam: (page) => page.nextCursor,
    retry: false,
  });
  const selectedLookup = useQuery({
    queryKey: ['record-creator', kind, scope, value.creatorId],
    queryFn: () => load(value.creatorId ?? ''),
    enabled: Boolean(value.creatorId),
    retry: false,
  });
  const options = creators.data?.pages.flatMap((page) => page.items) ?? [];
  const selectedOption =
    selected?.actorId === value.creatorId
      ? selected
      : selectedLookup.data?.items.find((item) => item.actorId === value.creatorId);
  const visible =
    selectedOption && !options.some((item) => item.actorId === selectedOption.actorId)
      ? [selectedOption, ...options]
      : options;
  return (
    <div className="flex flex-wrap items-end gap-3" data-testid="record-search-filters">
      <FormField label={tr ? 'Oluşturma tarihi başlangıcı' : 'Created from'}>
        <input
          className="border-line bg-surface rounded-md border px-3 py-2 text-sm"
          type="date"
          value={value.createdDateFrom ?? ''}
          max={value.createdDateTo}
          onChange={(e) => onChange({ ...value, createdDateFrom: e.target.value })}
        />
      </FormField>
      <FormField label={tr ? 'Oluşturma tarihi bitişi' : 'Created to'}>
        <input
          className="border-line bg-surface rounded-md border px-3 py-2 text-sm"
          type="date"
          value={value.createdDateTo ?? ''}
          min={value.createdDateFrom}
          onChange={(e) => onChange({ ...value, createdDateTo: e.target.value })}
        />
      </FormField>
      <div className="grid gap-1">
        <label className="text-sm font-medium" htmlFor={`${kind}-creator-search`}>
          {tr ? 'Oluşturan ara' : 'Search creator'}
        </label>
        <input
          id={`${kind}-creator-search`}
          className="border-line bg-surface rounded-md border px-3 py-2 text-sm"
          value={q}
          maxLength={120}
          onChange={(e) => setQ(e.target.value)}
          placeholder={tr ? 'Ad ile ara' : 'Search by name'}
        />
      </div>
      <FormField label={tr ? 'Oluşturan' : 'Creator'}>
        <Select
          name="creatorId"
          value={value.creatorId ?? ''}
          onChange={(e) => {
            const item = visible.find((option) => option.actorId === e.target.value);
            setSelected(item ?? null);
            onChange({ ...value, creatorId: e.target.value });
          }}
          options={visible.map((item) => ({ value: item.actorId, label: item.displayName }))}
          placeholder={tr ? 'Tümü' : 'All'}
          className="w-56"
        />
      </FormField>
      {creators.hasNextPage ? (
        <Button
          type="button"
          size="sm"
          variant="secondary"
          disabled={creators.isFetchingNextPage}
          onClick={() => void creators.fetchNextPage()}
        >
          {tr ? 'Daha fazla oluşturan' : 'More creators'}
        </Button>
      ) : null}
      {creators.isError ? (
        <span role="alert" className="text-sm text-danger">
          {tr ? 'Oluşturanlar yüklenemedi.' : 'Could not load creators.'}
        </span>
      ) : null}
    </div>
  );
}
