import { beforeEach, describe, expect, it, vi } from "vitest";

// The sync module and the store both reach for localStorage, which the test
// runtime does not provide. The fake must be in place before the imports at
// the bottom of this block.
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
function serverSettings(
  overrides: Partial<{
    show_only_unread_feeds: boolean;
    reader_layout: string;
    mark_read_mode: string;
  }> = {},
) {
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
  usePreferencesStore.setState({
    articleOrder: "newest",
    readerLayout: "side",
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
});

describe("setArticleOrderPreference", () => {
  it("applies and persists a new article order", async () => {
    await setArticleOrderPreference("oldest");

    expect(usePreferencesStore.getState().articleOrder).toBe("oldest");
    expect(updateSettings).toHaveBeenCalledWith({ article_order: "oldest" });
  });

  it("does not save the order that is already selected", async () => {
    usePreferencesStore.setState({ articleOrder: "oldest" });

    await setArticleOrderPreference("oldest");

    expect(updateSettings).not.toHaveBeenCalled();
  });

  it("restores the previous order when the save fails", async () => {
    updateSettings.mockRejectedValue(new APIError(500, "boom"));

    await setArticleOrderPreference("oldest");

    expect(usePreferencesStore.getState().articleOrder).toBe("newest");
    expect(toastError).toHaveBeenCalledWith("Failed to save the setting.");
  });
});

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

describe("setReaderLayoutPreference", () => {
  it("applies and persists a new reader layout", async () => {
    await setReaderLayoutPreference("center");

    expect(usePreferencesStore.getState().readerLayout).toBe("center");
    expect(updateSettings).toHaveBeenCalledWith({ reader_layout: "center" });
  });

  it("does not save the layout that is already selected", async () => {
    usePreferencesStore.setState({ readerLayout: "center" });

    await setReaderLayoutPreference("center");

    expect(updateSettings).not.toHaveBeenCalled();
  });

  it("restores the previous layout when the save fails", async () => {
    updateSettings.mockRejectedValue(new APIError(500, "boom"));

    await setReaderLayoutPreference("center");

    expect(usePreferencesStore.getState().readerLayout).toBe("side");
    expect(toastError).toHaveBeenCalledWith("Failed to save the setting.");
  });
});

describe("pullRemoteSettings: reader layout", () => {
  it("applies a server layout over the cached one", async () => {
    getSettings.mockResolvedValue(serverSettings({ reader_layout: "center" }));

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().readerLayout).toBe("center");
  });

  it("applies a server side layout over a cached center", async () => {
    usePreferencesStore.setState({ readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings({ reader_layout: "side" }));

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().readerLayout).toBe("side");
  });

  it("keeps the local layout while the server has never been told", async () => {
    usePreferencesStore.setState({ readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().readerLayout).toBe("center");
  });

  it("ignores a server layout it does not understand", async () => {
    usePreferencesStore.setState({ readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings({ reader_layout: "wide" }));

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().readerLayout).toBe("center");
  });
});

describe("setMarkReadModePreference", () => {
  it("applies and persists a new mark-read mode", async () => {
    await setMarkReadModePreference("all");

    expect(usePreferencesStore.getState().markReadMode).toBe("all");
    expect(updateSettings).toHaveBeenCalledWith({ mark_read_mode: "all" });
  });

  it("does not save the mode that is already selected", async () => {
    usePreferencesStore.setState({ markReadMode: "all" });

    await setMarkReadModePreference("all");

    expect(updateSettings).not.toHaveBeenCalled();
  });

  it("restores the previous mode when the save fails", async () => {
    updateSettings.mockRejectedValue(new APIError(500, "boom"));

    await setMarkReadModePreference("all");

    expect(usePreferencesStore.getState().markReadMode).toBe("loaded");
    expect(toastError).toHaveBeenCalledWith("Failed to save the setting.");
  });
});

describe("pullRemoteSettings: mark-read mode", () => {
  it("applies a server all mode over the cached loaded mode", async () => {
    getSettings.mockResolvedValue(serverSettings({ mark_read_mode: "all" }));

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().markReadMode).toBe("all");
  });

  it("applies a server loaded mode over the cached all mode", async () => {
    usePreferencesStore.setState({ markReadMode: "all" });
    getSettings.mockResolvedValue(
      serverSettings({ mark_read_mode: "loaded" }),
    );

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().markReadMode).toBe("loaded");
  });

  it("keeps the local mode while the server has never been told", async () => {
    usePreferencesStore.setState({ markReadMode: "all" });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().markReadMode).toBe("all");
  });

  it("ignores a server mode it does not understand", async () => {
    usePreferencesStore.setState({ markReadMode: "all" });
    getSettings.mockResolvedValue(
      serverSettings({ mark_read_mode: "everything" }),
    );

    await pullRemoteSettings();

    expect(usePreferencesStore.getState().markReadMode).toBe("all");
  });
});

describe("pullRemoteSettings: seed", () => {
  it("seeds a locally chosen layout on the first sync", async () => {
    // A preferences blob means this browser's choices predate the sync; the
    // server has never been told, so the first pull promotes them.
    storage.delete("fusion-preferences-origin");
    storage.set(
      "fusion-preferences",
      JSON.stringify({ state: { readerLayout: "center" }, version: 0 }),
    );
    usePreferencesStore.setState({ readerLayout: "center" });
    getSettings.mockResolvedValue(serverSettings());

    await pullRemoteSettings();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({ reader_layout: "center" }),
    );
  });
});
