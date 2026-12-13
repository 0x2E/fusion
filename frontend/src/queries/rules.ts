import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  ruleAPI,
  type FilterRule,
  type RuleRequest,
} from "@/lib/api";
import { queryKeys } from "./keys";

export const ruleQueries = {
  list: () =>
    queryOptions({
      queryKey: queryKeys.rules.list(),
      queryFn: async () => {
        const res = await ruleAPI.list();
        return res.data;
      },
    }),
};

export function useRules() {
  return useQuery(ruleQueries.list());
}

// A dry run is an explicit, user-triggered scan, so it is a mutation: every
// call hits the backend instead of being served from a request-keyed cache.
export function useDryRunRule() {
  return useMutation({
    mutationFn: async (request: RuleRequest) => {
      const res = await ruleAPI.preview(request);
      return res.data!;
    },
  });
}

export function useCreateRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (request: RuleRequest) => {
      const res = await ruleAPI.create(request);
      return res.data!;
    },
    onSuccess: (rule) => {
      qc.setQueryData(queryKeys.rules.list(), (old: FilterRule[] | undefined) =>
        old ? [...old, rule] : [rule],
      );
    },
  });
}

export function useUpdateRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      id,
      request,
    }: {
      id: number;
      request: RuleRequest;
    }) => {
      const res = await ruleAPI.update(id, request);
      return res.data!;
    },
    onSuccess: (updated) => {
      qc.setQueryData(queryKeys.rules.list(), (old: FilterRule[] | undefined) =>
        old?.map((rule) => (rule.id === updated.id ? updated : rule)),
      );
    },
  });
}

export function useDeleteRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      await ruleAPI.delete(id);
      return id;
    },
    onSuccess: (id) => {
      qc.setQueryData(queryKeys.rules.list(), (old: FilterRule[] | undefined) =>
        old?.filter((rule) => rule.id !== id),
      );
    },
  });
}

export function useApplyRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      const res = await ruleAPI.apply(id);
      return res.data!;
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.items.all });
      qc.invalidateQueries({ queryKey: queryKeys.feeds.all });
      qc.invalidateQueries({ queryKey: queryKeys.bookmarks.all });
    },
  });
}
