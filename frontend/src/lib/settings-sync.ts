import { useEffect, useRef } from "react";
import { useTheme } from "next-themes";
import { toast } from "sonner";
import {
  APIError,
  settingsAPI,
  type Settings,
  type UpdateSettingsRequest,
} from "@/lib/api";
import { translate } from "@/lib/i18n";
import { ensureLocaleMessages } from "@/lib/i18n/messages";
import {
  isArticleOrder,
  isArticlePageSize,
  isReaderLayout,
  isAutoMarkRead,
  isMarkReadMode,
  isSupportedLocale,
  usePreferencesStore,
  type ArticleOrder,
  type MarkReadMode,
  type ReaderLayout,
} from "@/store/preferences";

const THEMES = ["light", "dark", "system"] as const;

// The remote settings pull runs once per document, after the session probe.
// Server values win over the localStorage cache (which stays the first-paint /
// offline fallback), so preferences follow the user across devices and
// browsers (#167). A null server value means "never chosen": keep local. A
// failed pull keeps local values and is not retried until the next page load.
let settingsPulled = false;

// Sign-out does a full page navigation, which discards module state anyway;
// resetting here keeps the pull honest even if that ever changes.
export function resetSettingsPull() {
  settingsPulled = false;
}

// The persisted preferences blob is written by both user choices and this
// sync (any store write persists both keys). The marker records which side
// owns it: only a user-owned blob may seed the server, so values that merely
// defaulted on this browser are never promoted to explicit choices on a
// later load. Evaluated once, when the pull first runs.
const PREFERENCES_ORIGIN_KEY = "fusion-preferences-origin";

function readPreferencesOrigin(): "user" | "sync" | null {
  const value = localStorage.getItem(PREFERENCES_ORIGIN_KEY);
  return value === "user" || value === "sync" ? value : null;
}

function markPreferencesOrigin(origin: "user" | "sync") {
  localStorage.setItem(PREFERENCES_ORIGIN_KEY, origin);
}

// A first-load seed may still be in flight when the user changes a setting;
// user writes wait for it so the seed cannot land on top of them.
let seedPromise: Promise<unknown> = Promise.resolve();

function waitForSettingsSeed(): Promise<unknown> {
  return seedPromise;
}

// beforeLoad runs outside the ThemeProvider, so the theme application waits
// for a mounted listener under it. The pending value is one-shot: next-themes
// recreates its setTheme callback on every theme change, so re-running an
// effect that re-applies a stale pending value would fight the user's own
// theme picks and cross-tab storage sync.
let pendingRemoteTheme: string | null = null;
const themeListeners = new Set<(theme: string) => void>();

function dispatchRemoteTheme(theme: string) {
  if (themeListeners.size > 0) {
    for (const listener of themeListeners) {
      listener(theme);
    }
    return;
  }
  pendingRemoteTheme = theme;
}

export function useRemoteThemeSync() {
  const setThemeRef = useRef(useTheme().setTheme);
  setThemeRef.current = useTheme().setTheme;

  useEffect(() => {
    if (pendingRemoteTheme !== null) {
      const theme = pendingRemoteTheme;
      pendingRemoteTheme = null;
      setThemeRef.current(theme);
    }
    const listener = (theme: string) => setThemeRef.current(theme);
    themeListeners.add(listener);
    return () => {
      themeListeners.delete(listener);
    };
  }, []);
}

export async function pullRemoteSettings(): Promise<void> {
  if (settingsPulled) {
    return;
  }
  settingsPulled = true;

  // Classify before the first await: a failed GET must not defer this to a
  // later load, after user edits have created the blob and turned this
  // browser's defaults into "user" values. Nothing else can write the blob
  // yet — beforeLoad has not rendered any UI.
  try {
    if (readPreferencesOrigin() === null) {
      markPreferencesOrigin(
        localStorage.getItem("fusion-preferences") !== null ? "user" : "sync",
      );
    }
  } catch {
    // Storage failure: classification retries on the next page load.
  }

  let settings: Settings | undefined;
  try {
    settings = (await settingsAPI.get()).data;
  } catch {
    return;
  }
  if (!settings) {
    return;
  }

  try {
    seedUnsetSettings(settings);

    const preferences = usePreferencesStore.getState();
    if (
      settings.article_page_size !== null &&
      isArticlePageSize(settings.article_page_size) &&
      settings.article_page_size !== preferences.articlePageSize
    ) {
      usePreferencesStore
        .getState()
        .setArticlePageSize(settings.article_page_size);
    }

    if (
      settings.article_order !== null &&
      isArticleOrder(settings.article_order) &&
      settings.article_order !== preferences.articleOrder
    ) {
      usePreferencesStore.getState().setArticleOrder(settings.article_order);
    }

    if (
      settings.reader_layout !== null &&
      isReaderLayout(settings.reader_layout) &&
      settings.reader_layout !== preferences.readerLayout
    ) {
      usePreferencesStore.getState().setReaderLayout(settings.reader_layout);
    }

    if (
      settings.auto_mark_read !== null &&
      isAutoMarkRead(settings.auto_mark_read) &&
      settings.auto_mark_read !== preferences.autoMarkRead
    ) {
      usePreferencesStore.getState().setAutoMarkRead(settings.auto_mark_read);
    }

    if (
      settings.show_only_unread_feeds !== null &&
      settings.show_only_unread_feeds !== preferences.showOnlyUnreadFeeds
    ) {
      usePreferencesStore
        .getState()
        .setShowOnlyUnreadFeeds(settings.show_only_unread_feeds);
    }

    if (
      settings.mark_read_mode !== null &&
      isMarkReadMode(settings.mark_read_mode) &&
      settings.mark_read_mode !== preferences.markReadMode
    ) {
      usePreferencesStore.getState().setMarkReadMode(settings.mark_read_mode);
    }

    const storedTheme = localStorage.getItem("theme");
    if (
      settings.theme !== null &&
      (THEMES as readonly string[]).includes(settings.theme) &&
      settings.theme !== storedTheme
    ) {
      dispatchRemoteTheme(settings.theme);
    }

    if (
      settings.locale !== null &&
      isSupportedLocale(settings.locale) &&
      settings.locale !== preferences.locale
    ) {
      // Load the catalog first so the switch does not flash English. A failed
      // catalog load keeps the local locale; the sync retries on the next
      // page load and must not fail the navigation.
      await ensureLocaleMessages(settings.locale);
      usePreferencesStore.getState().setLocale(settings.locale);
    }
  } catch {
    // Storage failures (quota exceeded, read-only storage) and anything else
    // after a successful GET must keep local values and not fail the route;
    // the sync retries on the next page load.
  }
}

// A server null means the user never saved a preference. Only a blob that
// already existed when sync first ran counts as user choices: one written by
// applying server values holds defaults this browser never chose. The theme
// key only ever holds a value next-themes wrote for an explicit pick (a
// failed save deliberately keeps the pick instead of writing the implicit
// default back), so its presence alone qualifies the value.
function seedUnsetSettings(settings: Settings): void {
  const seed: UpdateSettingsRequest = {};

  if (readPreferencesOrigin() === "user") {
    const preferences = usePreferencesStore.getState();
    if (settings.locale === null) {
      seed.locale = preferences.locale;
    }
    if (settings.article_page_size === null) {
      seed.article_page_size = preferences.articlePageSize;
    }
    if (settings.article_order === null) {
      seed.article_order = preferences.articleOrder;
    }
    if (settings.reader_layout === null) {
      seed.reader_layout = preferences.readerLayout;
    }
  }

  const storedTheme = localStorage.getItem("theme");
  if (
    settings.theme === null &&
    storedTheme !== null &&
    (THEMES as readonly string[]).includes(storedTheme)
  ) {
    seed.theme = storedTheme;
  }

  if (Object.keys(seed).length === 0) {
    return;
  }
  // Best effort: a failed seed simply retries on the next page load.
  seedPromise = settingsAPI.update(seed).catch(() => undefined);
}

export type SettingsChangeField =
  | "locale"
  | "theme"
  | "pageSize"
  | "autoMarkRead"
  | "showOnlyUnreadFeeds"
  | "articleOrder"
  | "readerLayout"
  | "markReadMode";

// Module scope so the counters survive unmounting a tab, the dialog or the
// article list: a late-failing save from an old mount must not revert a newer
// change made on a new one. The generation is taken synchronously when the
// user makes the change.
const changeGenerations: Record<SettingsChangeField, number> = {
  locale: 0,
  theme: 0,
  pageSize: 0,
  autoMarkRead: 0,
  showOnlyUnreadFeeds: 0,
  articleOrder: 0,
  readerLayout: 0,
  markReadMode: 0,
};

export function beginSettingChange(field: SettingsChangeField): number {
  return ++changeGenerations[field];
}

export function isSettingChangeCurrent(
  field: SettingsChangeField,
  generation: number,
): boolean {
  return changeGenerations[field] === generation;
}

// Applies a preference locally right away and persists just that key. The
// generation ensures a stale in-flight save (awaited catalog load, seed, or
// slow PATCH) neither sends nor errors after a newer change has superseded
// it. On a failed save the caller's revert runs; a 401 is already handled by
// the global interceptor.
export async function applySettingChange(
  field: SettingsChangeField,
  generation: number,
  patch: UpdateSettingsRequest,
  apply: () => void,
  revert: () => void,
): Promise<void> {
  apply();
  try {
    // Let a first-load seed finish first so it cannot land on top of this
    // change; a superseded change skips the request entirely.
    await waitForSettingsSeed();
    if (!isSettingChangeCurrent(field, generation)) {
      return;
    }
    await settingsAPI.update(patch);
  } catch (error) {
    if (error instanceof APIError && error.status === 401) {
      return;
    }
    if (!isSettingChangeCurrent(field, generation)) {
      return;
    }
    revert();
    toast.error(translate("settings.syncFailed"));
  }
}

// The article-list order toggle persists its choice like the settings dialog
// rows do, so it follows the user across devices (#167). On failure the
// previous value is restored.
export async function setArticleOrderPreference(
  order: ArticleOrder,
): Promise<void> {
  const previous = usePreferencesStore.getState().articleOrder;
  if (previous === order) {
    return;
  }

  await applySettingChange(
    "articleOrder",
    beginSettingChange("articleOrder"),
    { article_order: order },
    () => usePreferencesStore.getState().setArticleOrder(order),
    () => usePreferencesStore.getState().setArticleOrder(previous),
  );
}

// Like the article-list order, the reader layout is picked inside the reader
// instead of the settings dialog and follows the user across devices.
export async function setReaderLayoutPreference(
  layout: ReaderLayout,
): Promise<void> {
  const previous = usePreferencesStore.getState().readerLayout;
  if (previous === layout) {
    return;
  }

  await applySettingChange(
    "readerLayout",
    beginSettingChange("readerLayout"),
    { reader_layout: layout },
    () => usePreferencesStore.getState().setReaderLayout(layout),
    () => usePreferencesStore.getState().setReaderLayout(previous),
  );
}

// The mark-as-read button mode is picked from the header split button's menu,
// so it persists like the other list preferences and follows the user.
export async function setMarkReadModePreference(
  mode: MarkReadMode,
): Promise<void> {
  const previous = usePreferencesStore.getState().markReadMode;
  if (previous === mode) {
    return;
  }

  await applySettingChange(
    "markReadMode",
    beginSettingChange("markReadMode"),
    { mark_read_mode: mode },
    () => usePreferencesStore.getState().setMarkReadMode(mode),
    () => usePreferencesStore.getState().setMarkReadMode(previous),
  );
}
