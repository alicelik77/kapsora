import { useSession, useTenantId } from '@kapsora/auth';
import { useInfiniteQuery } from '@tanstack/react-query';

import { directoryContextKey, useOps } from '../api';

const PAGE_SIZE = 100;

/** A person-filtered audit read; only the server can decide whether audit.read is tenant-wide. */
export function usePersonAccessLog(personId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  return useInfiniteQuery({
    queryKey: ['person-access-log', tenantId, context, personId],
    initialPageParam: null as string | null,
    queryFn: ({ pageParam }) =>
      ops.health.listAccessLog(tenantId, {
        personId,
        limit: PAGE_SIZE,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (lastPage, pages, lastPageParam) => {
      const cursor = lastPage.nextCursor;
      return !cursor ||
        cursor === lastPageParam ||
        pages.slice(0, -1).some((page) => page.nextCursor === cursor)
        ? undefined
        : cursor;
    },
    retry: false,
    staleTime: 0,
    gcTime: 0,
  });
}
