import { beforeEach, describe, expect, it, vi } from "vitest";

import type {
  ArticleOrder,
  MarkReadMode,
  ReaderLayout,
} from "@/store/preferences";
import { stubLocalStorage } from "@/test/storage";

// The sync module and the store both reach for localStorage, which the test
// runtime does not provide. The fake must be in place before the dynamic
// imports below.
const storage = stubLocalStorage();

const { getSettings, updateSettings } = vi.hoisted(() => ({
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
}));

vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api")>();
  return {
    ...actual,
    settingsAPI: { get: getSettings, update: updateSettings },
  };
});

// The locale catalog loads lazily; tests control when (and whether) it settles.
const { ensureLocaleMessages } = vi.hoisted(() => ({
  ensureLocaleMessages: vi.fn(),
}));
vi.mock("@/lib/i18n/messages", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/i18n/messages")>()),
  ensureLocaleMessages,
}));

const { toastError } = vi.hoisted(() => ({ toastError: vi.fn() }));
vi.mock("sonner", () => ({
  toast: { error: toastError, info: vi.fn(), success: vi.fn() },
}));

const {
  applySettingChange,
  beginSettingChange,
  pullRemoteSettings,
  resetSettingsPull,
  setArticleOrderPreference,
  setReaderLayoutPreference,
  setMarkReadModePreference,
} = await import("./settings-sync");
const { APIError } = await import("@/lib/api");
const { usePreferencesStore } = await import("@/store/preferences");

// Every field null means the server has never been told a preference; the
// individual tests override the one they care about.
function serverSettings(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      locale: null,
      article_page_size: null,
      article_order: null,
      theme: null,
      auto_mark_read: null,
      show_only_unread_feeds: null,
      reader_layout: null,
      mark_read_mode: null,
      updated_at: 1,
      ...overrides,
    },
  };
}

beforeEach(() => {
  storage.clear();
  // "sync" keeps seedUnsetSettings out of these tests: the pull is the
  // subject, not the first-load seed.
  storage.set("fusion-preferences-origin", "sync");
  resetSettingsPull();
  getSettings.mockReset();
  updateSettings.mockReset().mockResolvedValue({});
  toastError.mockReset();
  ensureLocaleMessages.mockReset().mockResolvedValue(undefined);
  usePreferencesStore.setState({
    locale: "en",
    articlePageSize: 10,
    articleOrder: "newest",
    readerLayout: "side",
    autoMarkRead: "open",
    showOnlyUnreadFeeds: false,
    markReadMode: "loaded",
  });
});

describe("applySettingChange", () => {
  it("applies the change locally before the save settles", async () => {
    const apply = vi.fn();

    const pending = applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 20 },
      apply,
      vi.fn(),
    );

    expect(apply).toHaveBeenCalledTimes(1);
    await pending;
    expect(updateSettings).toHaveBeenCalledWith({ article_page_size: 20 });
  });

  it("drops a save that a newer change has superseded", async () => {
    const revert = vi.fn();

    const pending = applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 20 },
      vi.fn(),
      revert,
    );
    beginSettingChange("pageSize");
    await pending;

    expect(updateSettings).not.toHaveBeenCalled();
    expect(revert).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it("keeps the change and stays quiet when the session expired", async () => {
    updateSettings.mockRejectedValue(new APIError(401, "unauthorized"));
    const revert = vi.fn();

    await applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 20 },
      vi.fn(),
      revert,
    );

    expect(revert).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it("waits for a first-load seed before saving", async () => {
    // A blob from a previous session makes the pull treat this browser's
    // values as user choices and seed the server with them; the seed request
    // stays in flight until the test releases it.
    storage.delete("fusion-preferences-origin");
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { articlePageSize: 20 }, version: 0 }),
    );
    getSettings.mockResolvedValue(serverSettings());
    let releaseSeed: () => void = () => {};
    updateSettings.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          releaseSeed = resolve;
        }),
    );
    const pull = pullRemoteSettings();
    await vi.waitFor(() => expect(updateSettings).toHaveBeenCalledTimes(1));

    const pending = applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 30 },
      vi.fn(),
      vi.fn(),
    );
    // The local change applies at once, but the save queues behind the seed
    // so the seed cannot land on top of it.
    await Promise.resolve();
    expect(updateSettings).toHaveBeenCalledTimes(1);

    releaseSeed();
    await pending;
    expect(updateSettings).toHaveBeenLastCalledWith({ article_page_size: 30 });
    await pull;
  });

  it("reverts the change and reports a failed save", async () => {
    updateSettings.mockRejectedValue(new APIError(500, "boom"));
    const revert = vi.fn();

    await applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 20 },
      vi.fn(),
      revert,
    );

    expect(revert).toHaveBeenCalledTimes(1);
    expect(toastError).toHaveBeenCalledWith("Failed to save the setting.");
  });

  it("stays quiet when a superseded save fails", async () => {
    let rejectSave: (error: Error) => void = () => {};
    updateSettings.mockImplementationOnce(
      () =>
        new Promise<void>((_resolve, reject) => {
          rejectSave = reject;
        }),
    );
    const revert = vi.fn();

    const pending = applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 20 },
      vi.fn(),
      revert,
    );
    await vi.waitFor(() => expect(updateSettings).toHaveBeenCalledTimes(1));
    // The user changes the setting again while the first save is in flight.
    beginSettingChange("pageSize");
    rejectSave(new APIError(500, "boom"));
    await pending;

    expect(revert).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it("does not let a change to one setting supersede another", async () => {
    const pending = applySettingChange(
      "pageSize",
      beginSettingChange("pageSize"),
      { article_page_size: 20 },
      vi.fn(),
      vi.fn(),
    );
    beginSettingChange("locale");
    await pending;

    expect(updateSettings).toHaveBeenCalledWith({ article_page_size: 20 });
  });
});

type EnumSetting = {
  name: string;
  key: "articleOrder" | "readerLayout" | "markReadMode";
  patchKey: "article_order" | "reader_layout" | "mark_read_mode";
  set: (value: string) => Promise<void>;
  // `initial` is what beforeEach puts in the store.
  initial: string;
  next: string;
  garbage: string;
};

const enumSettings: EnumSetting[] = [
  {
    name: "article order",
    key: "articleOrder",
    patchKey: "article_order",
    set: (value) => setArticleOrderPreference(value as ArticleOrder),
    initial: "newest",
    next: "oldest",
    garbage: "sideways",
  },
  {
    name: "reader layout",
    key: "readerLayout",
    patchKey: "reader_layout",
    set: (value) => setReaderLayoutPreference(value as ReaderLayout),
    initial: "side",
    next: "center",
    garbage: "wide",
  },
  {
    name: "mark-read mode",
    key: "markReadMode",
    patchKey: "mark_read_mode",
    set: (value) => setMarkReadModePreference(value as MarkReadMode),
    initial: "loaded",
    next: "all",
    garbage: "everything",
  },
];

describe.each(enumSettings)(
  "$name setting",
  ({ key, patchKey, set, initial, next, garbage }) => {
    it("applies and persists a new value", async () => {
      await set(next);

      expect(usePreferencesStore.getState()[key]).toBe(next);
      expect(updateSettings).toHaveBeenCalledWith({ [patchKey]: next });
    });

    it("does not save the value that is already selected", async () => {
      usePreferencesStore.setState({ [key]: next });

      await set(next);

      expect(updateSettings).not.toHaveBeenCalled();
    });

    it("restores the previous value when the save fails", async () => {
      updateSettings.mockRejectedValue(new APIError(500, "boom"));

      await set(next);

      expect(usePreferencesStore.getState()[key]).toBe(initial);
      expect(toastError).toHaveBeenCalledWith("Failed to save the setting.");
    });

    it("applies a server value over the cached one", async () => {
      getSettings.mockResolvedValue(serverSettings({ [patchKey]: next }));

      await pullRemoteSettings();

      expect(usePreferencesStore.getState()[key]).toBe(next);
    });

    it("applies a server default over a cached non-default", async () => {
      usePreferencesStore.setState({ [key]: next });
      getSettings.mockResolvedValue(serverSettings({ [patchKey]: initial }));

      await pullRemoteSettings();

      expect(usePreferencesStore.getState()[key]).toBe(initial);
    });

    it("keeps the local value while the server has never been told", async () => {
      usePreferencesStore.setState({ [key]: next });
      getSettings.mockResolvedValue(serverSettings());

      await pullRemoteSettings();

      expect(usePreferencesStore.getState()[key]).toBe(next);
    });

    it("ignores a server value it does not understand", async () => {
      usePreferencesStore.setState({ [key]: next });
      getSettings.mockResolvedValue(serverSettings({ [patchKey]: garbage }));

      await pullRemoteSettings();

      expect(usePreferencesStore.getState()[key]).toBe(next);
    });
  },
);

describe("pullRemoteSettings: show only unread", () => {
  it("applies a server false over a cached true", async () => {
    usePreferencesStore.setState({ showOnlyUnreadFeeds: true });
    getSettings.mockResolvedValue(
      serverSettings({ show_only_unread_feeds: false }),
    );

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().showOnlyUnreadFeeds).toBe(false);
  });

  it("applies a server true over a cached false", async () => {
    getSettings.mockResolvedValue(
      serverSettings({ show_only_unread_feeds: true }),
    );

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().showOnlyUnreadFeeds).toBe(true);
  });

  it("keeps the local value while the server has never been told", async () => {
    usePreferencesStore.setState({ showOnlyUnreadFeeds: true });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().showOnlyUnreadFeeds).toBe(true);
  });
});

describe("pullRemoteSettings: one-shot pull", () => {
  it("pulls once per document", async () => {
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();
    await pullRemoteSettings();

    expect(getSettings).toHaveBeenCalledTimes(1);
  });

  it("pulls again after the pull was reset", async () => {
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();
    resetSettingsPull();
    await pullRemoteSettings();

    expect(getSettings).toHaveBeenCalledTimes(2);
  });

  it("keeps local values and does not retry after a failed pull", async () => {
    usePreferencesStore.setState({ readerLayout: "center" });
    getSettings.mockRejectedValue(new APIError(500, "boom"));

    await pullRemoteSettings();
    await pullRemoteSettings();

    expect(getSettings).toHaveBeenCalledTimes(1);
    expect(usePreferencesStore.getState().readerLayout).toBe("center");
    expect(toastError).not.toHaveBeenCalled();
  });

  it("applies the server page size and auto mark-read option", async () => {
    getSettings.mockResolvedValue(
      serverSettings({ article_page_size: 50, auto_mark_read: "off" }),
    );

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().articlePageSize).toBe(50);
    expect(usePreferencesStore.getState().autoMarkRead).toBe("off");
  });

  it("ignores a server page size and auto mark-read option it does not offer", async () => {
    getSettings.mockResolvedValue(
      serverSettings({ article_page_size: 15, auto_mark_read: "sometimes" }),
    );

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().articlePageSize).toBe(10);
    expect(usePreferencesStore.getState().autoMarkRead).toBe("open");
  });
});

describe("pullRemoteSettings: locale", () => {
  it("loads the catalog before switching so the UI does not flash English", async () => {
    let releaseCatalog: () => void = () => {};
    ensureLocaleMessages.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          releaseCatalog = resolve;
        }),
    );
    getSettings.mockResolvedValue(serverSettings({ locale: "de" }));

    const pull = pullRemoteSettings();
    await vi.waitFor(() =>
      expect(ensureLocaleMessages).toHaveBeenCalledWith("de"),
    );
    expect(usePreferencesStore.getState().locale).toBe("en");

    releaseCatalog();
    await pull;

    expect(usePreferencesStore.getState().locale).toBe("de");
  });

  it("keeps the local locale when the catalog fails to load", async () => {
    ensureLocaleMessages.mockRejectedValue(new Error("chunk failed"));
    getSettings.mockResolvedValue(serverSettings({ locale: "de" }));

    await expect(pullRemoteSettings()).resolves.toBeUndefined();

    expect(usePreferencesStore.getState().locale).toBe("en");
  });

  it("ignores a server locale it does not support", async () => {
    getSettings.mockResolvedValue(serverSettings({ locale: "ja" }));

    await pullRemoteSettings();

    expect(ensureLocaleMessages).not.toHaveBeenCalled();
    expect(usePreferencesStore.getState().locale).toBe("en");
  });

  it("does not reload a locale the store already has", async () => {
    usePreferencesStore.setState({ locale: "de" });
    getSettings.mockResolvedValue(serverSettings({ locale: "de" }));

    await pullRemoteSettings();

    expect(ensureLocaleMessages).not.toHaveBeenCalled();
  });
});

describe("pullRemoteSettings: seeding an untold server", () => {
  function setOrigin(origin: "user" | "sync") {
    storage.set("fusion-preferences-origin", origin);
  }

  it("seeds every unset preference from a user-owned blob", async () => {
    setOrigin("user");
    usePreferencesStore.setState({
      locale: "de",
      articlePageSize: 20,
      articleOrder: "oldest",
      readerLayout: "center",
    });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith({
      locale: "de",
      article_page_size: 20,
      article_order: "oldest",
      reader_layout: "center",
    });
  });

  it("seeds only the preferences the server has never been told", async () => {
    setOrigin("user");
    usePreferencesStore.setState({ articleOrder: "oldest", readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings({ reader_layout: "side" }));

    await pullRemoteSettings();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.not.objectContaining({ reader_layout: expect.anything() }),
    );
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({ article_order: "oldest" }),
    );
  });

  it("does not promote the defaults of a sync-owned blob", async () => {
    setOrigin("sync");
    usePreferencesStore.setState({ locale: "de", readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(updateSettings).not.toHaveBeenCalled();
  });

  it("treats a first load with no stored blob as sync-owned", async () => {
    storage.delete("fusion-preferences-origin");
    storage.delete("fusion-preferences");
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(storage.get("fusion-preferences-origin")).toBe("sync");
    expect(updateSettings).not.toHaveBeenCalled();
  });

  it("treats a first load with a stored blob as user-owned and seeds from it", async () => {
    // A blob that predates the sync holds this browser's own choices.
    storage.delete("fusion-preferences-origin");
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { readerLayout: "center" }, version: 0 }),
    );
    usePreferencesStore.setState({ readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(storage.get("fusion-preferences-origin")).toBe("user");
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({ reader_layout: "center" }),
    );
  });

  it("seeds an explicit theme pick whatever owns the blob", async () => {
    setOrigin("sync");
    storage.set("theme", "dark");
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(updateSettings).toHaveBeenCalledWith({ theme: "dark" });
  });

  it("ignores a stored theme that is not a known choice", async () => {
    setOrigin("sync");
    storage.set("theme", "solarized");
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(updateSettings).not.toHaveBeenCalled();
  });

  it("survives a failed seed", async () => {
    setOrigin("user");
    updateSettings.mockRejectedValue(new APIError(500, "boom"));
    getSettings.mockResolvedValue(serverSettings());

    await expect(pullRemoteSettings()).resolves.toBeUndefined();

    expect(toastError).not.toHaveBeenCalled();
  });
});
