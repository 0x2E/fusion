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

const {
  articleOrderOptions,
  isArticleOrder,
  isMarkReadMode,
  isReaderLayout,
  markReadModeOptions,
  readerLayoutOptions,
  usePreferencesStore,
} = await import("./preferences");

const initialArticleOrder = usePreferencesStore.getState().articleOrder;
const initialReaderLayout = usePreferencesStore.getState().readerLayout;
const initialShowOnlyUnreadFeeds =
  usePreferencesStore.getState().showOnlyUnreadFeeds;

describe("article order preference", () => {
  beforeEach(() => {
    usePreferencesStore.setState({ articleOrder: "newest" });
  });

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

// Values survive in `storage` across tests to stand in for a page reload.
describe("show only unread preference", () => {
  it("is off by default", () => {
    expect(initialShowOnlyUnreadFeeds).toBe(false);
  });

  it("stays off for a preferences blob written before the setting existed", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({
        state: { locale: "de", articlePageSize: 20, autoMarkRead: "5" },
        version: 0,
      }),
    );

    await usePreferencesStore.persist.rehydrate();

    // The locale proves the legacy blob really hydrated (rather than the
    // test passing on the untouched default state).
    expect(usePreferencesStore.getState().locale).toBe("de");
    expect(usePreferencesStore.getState().showOnlyUnreadFeeds).toBe(false);
  });

  it("is written to storage so a reload restores it", async () => {
    usePreferencesStore.getState().setShowOnlyUnreadFeeds(true);

    const persisted = JSON.parse(storage.get("fusion-preferences") ?? "{}");
    expect(persisted.state.showOnlyUnreadFeeds).toBe(true);

    // A reload hydrates the saved `true` back, not only the missing-key case.
    await usePreferencesStore.persist.rehydrate();
    expect(usePreferencesStore.getState().showOnlyUnreadFeeds).toBe(true);
  });
});

describe("mark read mode preference", () => {
  beforeEach(() => {
    usePreferencesStore.setState({ markReadMode: "loaded" });
  });

  it("defaults to the loaded mode", () => {
    expect(usePreferencesStore.getState().markReadMode).toBe("loaded");
  });

  it("remembers the all mode across reloads", async () => {
    usePreferencesStore.getState().setMarkReadMode("all");

    const persisted = JSON.parse(storage.get("fusion-preferences") ?? "{}");
    expect(persisted.state.markReadMode).toBe("all");

    await usePreferencesStore.persist.rehydrate();
    expect(usePreferencesStore.getState().markReadMode).toBe("all");
  });

  it("normalizes a persisted mode it no longer understands", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { markReadMode: "everything" }, version: 0 }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(usePreferencesStore.getState().markReadMode).toBe("loaded");
  });

  it("falls back to loaded for unknown values", () => {
    usePreferencesStore.getState().setMarkReadMode("everything");

    expect(usePreferencesStore.getState().markReadMode).toBe("loaded");
  });

  it("accepts exactly the declared modes", () => {
    expect(markReadModeOptions).toEqual(["loaded", "all"]);
    for (const option of markReadModeOptions) {
      expect(isMarkReadMode(option)).toBe(true);
    }
    expect(isMarkReadMode("unread")).toBe(false);
  });
});

describe("reader layout preference", () => {
  beforeEach(() => {
    usePreferencesStore.setState({ readerLayout: "side" });
  });

  it("defaults to the side layout", () => {
    expect(initialReaderLayout).toBe("side");
  });

  it("remembers the centered layout across reloads", async () => {
    usePreferencesStore.getState().setReaderLayout("center");

    const persisted = JSON.parse(storage.get("fusion-preferences") ?? "{}");
    expect(persisted.state.readerLayout).toBe("center");

    await usePreferencesStore.persist.rehydrate();
    expect(usePreferencesStore.getState().readerLayout).toBe("center");
  });

  it("normalizes a persisted value it no longer understands", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { readerLayout: "wide" }, version: 0 }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(usePreferencesStore.getState().readerLayout).toBe("side");
  });

  it("falls back to the side layout for unknown values", () => {
    usePreferencesStore.getState().setReaderLayout("wide");

    expect(usePreferencesStore.getState().readerLayout).toBe("side");
  });

  it("accepts exactly the declared layout options", () => {
    expect(readerLayoutOptions).toEqual(["side", "center"]);
    for (const option of readerLayoutOptions) {
      expect(isReaderLayout(option)).toBe(true);
    }
    expect(isReaderLayout("centered")).toBe(false);
  });
});

describe("auto mark-read preference", () => {
  // Unknown values and a never-chosen server null both resolve to the default,
  // which is "open" for new installs (existing ones were pinned to "off" by
  // migration 013).
  it("falls back to open for unknown values", () => {
    usePreferencesStore.getState().setAutoMarkRead("sometimes");

    expect(usePreferencesStore.getState().autoMarkRead).toBe("open");
  });

  it("keeps an explicit off", () => {
    usePreferencesStore.getState().setAutoMarkRead("off");

    expect(usePreferencesStore.getState().autoMarkRead).toBe("off");
  });
});
