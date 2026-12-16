import { useMemo } from "react";
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { groupAPI, type Group } from "@/lib/api";
import { sortByName } from "@/lib/name-order";
import { usePreferencesStore } from "@/store/preferences";
import { queryKeys } from "./keys";

export const groupQueries = {
  list: (locale: string) =>
    queryOptions({
      queryKey: queryKeys.groups.list(),
      queryFn: async () => {
        const res = await groupAPI.list();
        return res.data;
      },
      // The cache keeps the server order; every reader gets the shared name
      // order for the current UI locale.
      select: (groups: Group[]) => sortByName(groups, locale),
    }),
};

export function useGroups() {
  const locale = usePreferencesStore((state) => state.locale);
  const options = useMemo(() => groupQueries.list(locale), [locale]);
  return useQuery(options);
}

export function useCreateGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      const res = await groupAPI.create({ name });
      return res.data!;
    },
    onSuccess: (group) => {
      qc.setQueryData(queryKeys.groups.list(), (old: Group[] | undefined) =>
        old ? [...old, group] : [group],
      );
    },
  });
}

export function useUpdateGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, name }: { id: number; name: string }) => {
      await groupAPI.update(id, { name });
      return { id, name };
    },
    onSuccess: ({ id, name }) => {
      qc.setQueryData(queryKeys.groups.list(), (old: Group[] | undefined) =>
        old?.map((g) => (g.id === id ? { ...g, name } : g)),
      );
    },
  });
}

export function useDeleteGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      await groupAPI.delete(id);
      return id;
    },
    onSuccess: (id) => {
      qc.setQueryData(queryKeys.groups.list(), (old: Group[] | undefined) =>
        old?.filter((g) => g.id !== id),
      );
      qc.invalidateQueries({ queryKey: queryKeys.feeds.all });
      // Deleting a group cascades to its filter rules on the backend.
      qc.invalidateQueries({ queryKey: queryKeys.rules.all });
    },
  });
}
