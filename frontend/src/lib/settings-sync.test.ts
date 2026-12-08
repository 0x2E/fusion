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
} = await import("./settings-sync");
const { APIError } = await import("@/lib/api");
const { usePreferencesStore } = await import("@/store/preferences");

// Every field null means the server has never been told a preference; the
// individual tests override the one they care about.
function serverSettings(
  overrides: Partial<{
    show_only_unread_feeds: boolean;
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
  usePreferencesStore.setState({ showOnlyUnreadFeeds: false });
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
