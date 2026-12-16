import { createLazyFileRoute } from "@tanstack/react-router";
import { ArticleList } from "@/components/article/article-list";

export const Route = createLazyFileRoute("/_app/feeds_/$feedId/$filter")({
  component: ArticleList,
});
