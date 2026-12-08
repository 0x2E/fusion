import { beforeEach, describe, expect, it, vi } from "vitest";

// The preferences store persists to localStorage, which the default node test
// environment does not provide. Stub it before importing the store.
const storage = new Map<string, string>();
vi.stubGlobal("localStorage", {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => void storage.set(key, value),
  removeItem: (key: string) => void storage.delete(key),
  clear: () => storage.clear(),
  key: (index: number) => [...storage.keys()][index] ?? null,
  get length() {
    return storage.size;
  },
});

const { articleOrderOptions, isArticleOrder, usePreferencesStore } =
  await import("./preferences");

const initialArticleOrder = usePreferencesStore.getState().articleOrder;

beforeEach(() => {
  usePreferencesStore.setState({ articleOrder: "newest" });
});

describe("article order preference", () => {
  it("defaults to newest-first", () => {
    expect(initialArticleOrder).toBe("newest");
  });

  it("remembers oldest-first across reloads", async () => {
    usePreferencesStore.getState().setArticleOrder("oldest");

    const persisted = JSON.parse(storage.get("fusion-preferences") ?? "{}");
    expect(persisted.state.articleOrder).toBe("oldest");

    await usePreferencesStore.persist.rehydrate();
    expect(usePreferencesStore.getState().articleOrder).toBe("oldest");
  });

  it("normalizes a persisted value it no longer understands", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { articleOrder: "sideways" }, version: 0 }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(usePreferencesStore.getState().articleOrder).toBe("newest");
  });

  it("falls back to newest-first for unknown values", () => {
    usePreferencesStore.getState().setArticleOrder("sideways");

    expect(usePreferencesStore.getState().articleOrder).toBe("newest");
  });

  it("accepts exactly the declared order options", () => {
    expect(articleOrderOptions).toEqual(["newest", "oldest"]);
    for (const option of articleOrderOptions) {
      expect(isArticleOrder(option)).toBe(true);
    }
    expect(isArticleOrder("newest-first")).toBe(false);
  });
});
