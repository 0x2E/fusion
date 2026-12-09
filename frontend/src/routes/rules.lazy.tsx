import { createLazyFileRoute } from "@tanstack/react-router";
import { RulesPage } from "@/components/rules/rules-page";

export const Route = createLazyFileRoute("/rules")({
  component: RulesPage,
});
