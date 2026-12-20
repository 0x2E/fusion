import { beforeEach, describe, expect, it } from "vitest";
import { stubLocalStorage } from "@/test/storage";

// The preferences store persists to localStorage, which the default node test
// environment does not provide. Stub it before importing the store.
const storage = stubLocalStorage();

const {
  articleOrderOptions,
  articlePageSizeOptions,
  autoMarkReadDelayMs,
  autoMarkReadOptions,
  isArticleOrder,
  isArticlePageSize,
  isAutoMarkRead,
  isMarkReadMode,
  isReaderLayout,
  isSupportedLocale,
  markReadModeOptions,
  readerLayoutOptions,
  supportedLocales,
  usePreferencesStore,
} = await import("./preferences");

// The defaults as the store boots, before any test touches it.
const initial = usePreferencesStore.getState();

function state() {
  return usePreferencesStore.getState();
}

function persistedState() {
  return JSON.parse(storage.get("fusion-preferences") ?? "{}").state;
}

// Simulates a page reload: the in-memory store is back at its defaults while
// the blob the previous session wrote is still in storage.
async function reload() {
  const blob = storage.get("fusion-preferences");
  usePreferencesStore.setState(initial);
  if (blob !== undefined) {
    storage.set("fusion-preferences", blob);
  }
  await usePreferencesStore.persist.rehydrate();
}

// Every test starts from the boot state with empty storage, so what a test
// reads back is what it wrote itself. Storage is cleared after the reset
// because setState persists.
beforeEach(() => {
  usePreferencesStore.setState(initial);
  storage.clear();
});

type EnumPreference = {
  name: string;
  key: "articleOrder" | "readerLayout" | "markReadMode" | "autoMarkRead";
  setter:
    | "setArticleOrder"
    | "setReaderLayout"
    | "setMarkReadMode"
    | "setAutoMarkRead";
  defaultValue: string;
  alternative: string;
  garbage: string;
  options: readonly string[];
  declared: string[];
  isOption: (value: string) => boolean;
};

// The closed sets are mirrored by the backend handler's allow-list, so they
// are pinned here: a new value must be added on both sides.
const enumPreferences: EnumPreference[] = [
  {
    name: "article order",
    key: "articleOrder",
    setter: "setArticleOrder",
    defaultValue: "newest",
    alternative: "oldest",
    garbage: "sideways",
    options: articleOrderOptions,
    declared: ["newest", "oldest"],
    isOption: isArticleOrder,
  },
  {
    name: "reader layout",
    key: "readerLayout",
    setter: "setReaderLayout",
    defaultValue: "side",
    alternative: "center",
    garbage: "wide",
    options: readerLayoutOptions,
    declared: ["side", "center"],
    isOption: isReaderLayout,
  },
  {
    name: "mark read mode",
    key: "markReadMode",
    setter: "setMarkReadMode",
    defaultValue: "loaded",
    alternative: "all",
    garbage: "everything",
    options: markReadModeOptions,
    declared: ["loaded", "all"],
    isOption: isMarkReadMode,
  },
  {
    // Defaults to "open" for new installs; existing ones were pinned to "off"
    // by migration 013, so "off" must stay a real, selectable value.
    name: "auto mark-read",
    key: "autoMarkRead",
    setter: "setAutoMarkRead",
    defaultValue: "open",
    alternative: "off",
    garbage: "sometimes",
    options: autoMarkReadOptions,
    declared: ["off", "open", "5", "10", "30"],
    isOption: isAutoMarkRead,
  },
];

describe.each(enumPreferences)(
  "$name preference",
  ({ key, setter, defaultValue, alternative, garbage, options, declared, isOption }) => {
    it("boots with the default", () => {
      expect(initial[key]).toBe(defaultValue);
    });

    it("accepts exactly the declared options", () => {
      expect(options).toEqual(declared);
      for (const option of declared) {
        expect(isOption(option)).toBe(true);
        state()[setter](option);
        expect(state()[key]).toBe(option);
      }
      expect(isOption(garbage)).toBe(false);
    });

    it("falls back to the default for unknown values", () => {
      state()[setter](alternative);

      state()[setter](garbage);

      expect(state()[key]).toBe(defaultValue);
    });

    it("remembers the choice across reloads", async () => {
      state()[setter](alternative);
      expect(persistedState()[key]).toBe(alternative);

      await reload();

      expect(state()[key]).toBe(alternative);
    });

    it("normalizes a persisted value it no longer understands", async () => {
      state()[setter](alternative);
      storage.set(
        "fusion-preferences",
        JSON.stringify({ state: { [key]: garbage }, version: 0 }),
      );

      await usePreferencesStore.persist.rehydrate();

      expect(state()[key]).toBe(defaultValue);
    });
  },
);

describe("autoMarkReadDelayMs", () => {
  it("disables the feature for off", () => {
    expect(autoMarkReadDelayMs("off")).toBeNull();
  });

  it("marks immediately for open", () => {
    expect(autoMarkReadDelayMs("open")).toBe(0);
  });

  it("converts the numeric options from seconds to milliseconds", () => {
    expect(autoMarkReadDelayMs("5")).toBe(5_000);
    expect(autoMarkReadDelayMs("10")).toBe(10_000);
    expect(autoMarkReadDelayMs("30")).toBe(30_000);
  });

  it("is defined for every declared option", () => {
    for (const option of autoMarkReadOptions) {
      const delay = autoMarkReadDelayMs(option);
      expect(delay === null || Number.isFinite(delay)).toBe(true);
    }
  });
});

describe("article page size preference", () => {
  it("boots with ten articles per page", () => {
    expect(initial.articlePageSize).toBe(10);
  });

  it("accepts exactly the declared sizes", () => {
    expect(articlePageSizeOptions).toEqual([10, 20, 30, 50, 100]);
    for (const size of articlePageSizeOptions) {
      expect(isArticlePageSize(size)).toBe(true);
      state().setArticlePageSize(size);
      expect(state().articlePageSize).toBe(size);
    }
    expect(isArticlePageSize(15)).toBe(false);
  });

  it("falls back to the default for sizes outside the set", () => {
    state().setArticlePageSize(50);

    state().setArticlePageSize(15);

    expect(state().articlePageSize).toBe(10);
  });

  it("remembers the size across reloads", async () => {
    state().setArticlePageSize(50);
    expect(persistedState().articlePageSize).toBe(50);

    await reload();

    expect(state().articlePageSize).toBe(50);
  });

  it("normalizes a persisted size it no longer offers", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { articlePageSize: 25 }, version: 0 }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(state().articlePageSize).toBe(10);
  });
});

describe("locale preference", () => {
  it.each([
    ["de", "de"],
    ["DE", "de"],
    ["zh-CN", "zh"],
    ["pt_BR", "pt"],
    ["sv-SE", "sv"],
    ["en-US", "en"],
  ])("resolves %s to %s", (input, expected) => {
    state().setLocale(input);

    expect(state().locale).toBe(expected);
  });

  // The boot default follows the browser language, so it differs between
  // machines; compare against the value captured at boot.
  it.each(["ja", "xx-YY", ""])("falls back to the default for %j", (input) => {
    state().setLocale("de");

    state().setLocale(input);

    expect(state().locale).toBe(initial.locale);
  });

  it("accepts exactly the supported locale codes", () => {
    for (const locale of supportedLocales) {
      expect(isSupportedLocale(locale)).toBe(true);
    }
    // The guard is strict; only setLocale normalizes regional variants.
    expect(isSupportedLocale("en-US")).toBe(false);
    expect(isSupportedLocale("DE")).toBe(false);
  });

  it("normalizes a persisted regional locale", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { locale: "fr-CA" }, version: 0 }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(state().locale).toBe("fr");
  });
});

describe("show only unread preference", () => {
  it("is off by default", () => {
    expect(initial.showOnlyUnreadFeeds).toBe(false);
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
    expect(state().locale).toBe("de");
    expect(state().showOnlyUnreadFeeds).toBe(false);
  });

  it("is written to storage so a reload restores it", async () => {
    state().setShowOnlyUnreadFeeds(true);
    expect(persistedState().showOnlyUnreadFeeds).toBe(true);

    await reload();

    expect(state().showOnlyUnreadFeeds).toBe(true);
  });

  it("only treats a stored true as on", async () => {
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { showOnlyUnreadFeeds: "true" }, version: 0 }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(state().showOnlyUnreadFeeds).toBe(false);
  });
});
