import { createLazyFileRoute } from "@tanstack/react-router";
import { ArticleList } from "@/components/article/article-list";

export const Route = createLazyFileRoute("/_app/groups/$groupId/$filter")({
  component: ArticleList,
});
