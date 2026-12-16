import { createFileRoute } from "@tanstack/react-router";

export interface RulesSearch {
  // "feed:<id>" or "group:<id>" opens a new rule with that scope.
  scope?: string;
}

export const Route = createFileRoute("/_app/rules")({
  validateSearch: (search: Record<string, unknown>): RulesSearch => {
    if (typeof search.scope !== "string") return {};
    return { scope: search.scope };
  },
});
