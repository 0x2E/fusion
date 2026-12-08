import { beforeAll, describe, expect, it, vi } from "vitest";

// The store builds its JSON storage from `localStorage` when the module is
// evaluated, so the fake has to exist before the dynamic import below (the
// test runtime has no DOM). Values survive in `memory` across the two tests to
// stand in for a page reload.
const memory = new Map<string, string>();

vi.stubGlobal("localStorage", {
  getItem: (key: string) => memory.get(key) ?? null,
  setItem: (key: string, value: string) => {
    memory.set(key, value);
  },
  removeItem: (key: string) => {
    memory.delete(key);
  },
  clear: () => {
    memory.clear();
  },
});

const PREFERENCES_KEY = "fusion-preferences";

let usePreferencesStore: typeof import("./preferences").usePreferencesStore;

beforeAll(async () => {
  ({ usePreferencesStore } = await import("./preferences"));
});

describe("showOnlyUnreadFeeds persistence", () => {
  it("stays off for a preferences blob written before the setting existed", async () => {
    memory.set(
      PREFERENCES_KEY,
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

    const persisted = JSON.parse(memory.get(PREFERENCES_KEY) ?? "{}");
    expect(persisted.state.showOnlyUnreadFeeds).toBe(true);

    // A reload hydrates the saved `true` back, not only the missing-key case.
    await usePreferencesStore.persist.rehydrate();
    expect(usePreferencesStore.getState().showOnlyUnreadFeeds).toBe(true);
  });
});
