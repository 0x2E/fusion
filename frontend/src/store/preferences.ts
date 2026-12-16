import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

export const supportedLocales = [
  "en",
  "zh",
  "de",
  "fr",
  "es",
  "ru",
  "pt",
  "sv",
] as const;
export type AppLocale = (typeof supportedLocales)[number];

export const articlePageSizeOptions = [10, 20, 30, 50, 100] as const;
export type ArticlePageSize = (typeof articlePageSizeOptions)[number];

export const articleOrderOptions = ["newest", "oldest"] as const;
export type ArticleOrder = (typeof articleOrderOptions)[number];

// Closed set mirrored by the backend handler's allow-list: the article reader
// is either the right-side drawer or a centered full-screen column.
export const readerLayoutOptions = ["side", "center"] as const;
export type ReaderLayout = (typeof readerLayoutOptions)[number];

// Closed set mirrored by the backend handler's allow-list. "open" marks an
// article read the moment it is opened; the numeric strings are delays in
// seconds. "off" is a real value (not null): null on the server means "never
// chosen" and the client falls back to "open". Existing installs had their
// null pinned to "off" by migration 013, so only new installs get "open".
export const autoMarkReadOptions = ["off", "open", "5", "10", "30"] as const;
export type AutoMarkRead = (typeof autoMarkReadOptions)[number];

// Mode of the header mark-as-read button. "loaded" marks only the articles
// currently fetched into the list; "all" marks every unread article in the
// current view. NULL on the server falls back to "loaded".
export const markReadModeOptions = ["loaded", "all"] as const;
export type MarkReadMode = (typeof markReadModeOptions)[number];

const localeSet = new Set<AppLocale>(supportedLocales);
const articlePageSizeSet = new Set<number>(articlePageSizeOptions);
const articleOrderSet = new Set<ArticleOrder>(articleOrderOptions);
const readerLayoutSet = new Set<ReaderLayout>(readerLayoutOptions);
const autoMarkReadSet = new Set<AutoMarkRead>(autoMarkReadOptions);
const markReadModeSet = new Set<MarkReadMode>(markReadModeOptions);

function resolveSupportedLocale(locale: string): AppLocale | null {
  const normalized = locale.toLowerCase().replace("_", "-");

  if (localeSet.has(normalized as AppLocale)) {
    return normalized as AppLocale;
  }

  const languageCode = normalized.split("-")[0];
  if (localeSet.has(languageCode as AppLocale)) {
    return languageCode as AppLocale;
  }

  return null;
}

const defaultLocale: AppLocale =
  (typeof navigator !== "undefined" &&
    resolveSupportedLocale(navigator.language)) ||
  "en";
const defaultArticlePageSize: ArticlePageSize = 10;
const defaultArticleOrder: ArticleOrder = "newest";
const defaultReaderLayout: ReaderLayout = "side";
const defaultAutoMarkRead: AutoMarkRead = "open";
const defaultMarkReadMode: MarkReadMode = "loaded";

function normalizeLocale(locale: string): AppLocale {
  const supportedLocale = resolveSupportedLocale(locale);
  if (supportedLocale) {
    return supportedLocale;
  }

  return defaultLocale;
}

function normalizeArticlePageSize(size: number): ArticlePageSize {
  if (articlePageSizeSet.has(size)) {
    return size as ArticlePageSize;
  }

  return defaultArticlePageSize;
}

function normalizeOption<T extends string>(
  value: string | undefined | null,
  isOption: (candidate: string) => candidate is T,
  fallback: T,
): T {
  return value != null && isOption(value) ? value : fallback;
}

function normalizeArticleOrder(order: string | undefined | null): ArticleOrder {
  return normalizeOption(order, isArticleOrder, defaultArticleOrder);
}

function normalizeReaderLayout(layout: string | undefined | null): ReaderLayout {
  return normalizeOption(layout, isReaderLayout, defaultReaderLayout);
}

// Accepts undefined (key missing from an older persisted blob) and any
// garbage; both fall back to the default. A truthiness check would be wrong
// here: every non-"off" member is a meaningful value.
function normalizeAutoMarkRead(value: string | undefined | null): AutoMarkRead {
  return normalizeOption(value, isAutoMarkRead, defaultAutoMarkRead);
}

// "off" disables the feature; every other member maps to a delay where 0
// means "as soon as the article is open".
export function autoMarkReadDelayMs(option: AutoMarkRead): number | null {
  if (option === "off") {
    return null;
  }
  return option === "open" ? 0 : Number.parseInt(option, 10) * 1000;
}

// Only a stored `true` means on: a missing key (older blob) and any garbage
// fall back to the off default.
function normalizeShowOnlyUnreadFeeds(value: unknown): boolean {
  return value === true;
}

function normalizeMarkReadMode(
  value: string | undefined | null,
): MarkReadMode {
  return normalizeOption(value, isMarkReadMode, defaultMarkReadMode);
}

export interface PreferencesState {
  locale: AppLocale;
  articlePageSize: ArticlePageSize;
  articleOrder: ArticleOrder;
  readerLayout: ReaderLayout;
  autoMarkRead: AutoMarkRead;
  showOnlyUnreadFeeds: boolean;
  markReadMode: MarkReadMode;
  setLocale: (locale: string) => void;
  setArticlePageSize: (size: number) => void;
  setArticleOrder: (order: string) => void;
  setReaderLayout: (layout: string) => void;
  setAutoMarkRead: (option: string) => void;
  setShowOnlyUnreadFeeds: (enabled: boolean) => void;
  setMarkReadMode: (mode: string) => void;
}

export const usePreferencesStore = create<PreferencesState>()(
  persist(
    (set) => ({
      locale: defaultLocale,
      articlePageSize: defaultArticlePageSize,
      articleOrder: defaultArticleOrder,
      readerLayout: defaultReaderLayout,
      autoMarkRead: defaultAutoMarkRead,
      showOnlyUnreadFeeds: false,
      markReadMode: defaultMarkReadMode,
      setLocale: (locale) => set({ locale: normalizeLocale(locale) }),
      setArticlePageSize: (size) =>
        set({ articlePageSize: normalizeArticlePageSize(size) }),
      setArticleOrder: (order) =>
        set({ articleOrder: normalizeArticleOrder(order) }),
      setReaderLayout: (layout) =>
        set({ readerLayout: normalizeReaderLayout(layout) }),
      setAutoMarkRead: (option) =>
        set({ autoMarkRead: normalizeAutoMarkRead(option) }),
      setShowOnlyUnreadFeeds: (enabled) =>
        set({ showOnlyUnreadFeeds: normalizeShowOnlyUnreadFeeds(enabled) }),
      setMarkReadMode: (mode) =>
        set({ markReadMode: normalizeMarkReadMode(mode) }),
    }),
    {
      name: "fusion-preferences",
      storage: createJSONStorage(() => localStorage),
      partialize: (state) => ({
        locale: state.locale,
        articlePageSize: state.articlePageSize,
        articleOrder: state.articleOrder,
        readerLayout: state.readerLayout,
        autoMarkRead: state.autoMarkRead,
        showOnlyUnreadFeeds: state.showOnlyUnreadFeeds,
        markReadMode: state.markReadMode,
      }),
      merge: (persistedState, currentState) => {
        const persisted = persistedState as Partial<PreferencesState> | undefined;

        return {
          ...currentState,
          locale: normalizeLocale(persisted?.locale ?? currentState.locale),
          articlePageSize: normalizeArticlePageSize(
            persisted?.articlePageSize ?? currentState.articlePageSize,
          ),
          articleOrder: normalizeArticleOrder(
            persisted?.articleOrder ?? currentState.articleOrder,
          ),
          readerLayout: normalizeReaderLayout(
            persisted?.readerLayout ?? currentState.readerLayout,
          ),
          autoMarkRead: normalizeAutoMarkRead(
            persisted?.autoMarkRead ?? currentState.autoMarkRead,
          ),
          showOnlyUnreadFeeds: normalizeShowOnlyUnreadFeeds(
            persisted?.showOnlyUnreadFeeds ?? currentState.showOnlyUnreadFeeds,
          ),
          markReadMode: normalizeMarkReadMode(
            persisted?.markReadMode ?? currentState.markReadMode,
          ),
        };
      },
    },
  ),
);

export function getPreferredLocale(): AppLocale {
  return usePreferencesStore.getState().locale;
}

export function isSupportedLocale(locale: string): locale is AppLocale {
  return localeSet.has(locale as AppLocale);
}

export function isArticlePageSize(size: number): size is ArticlePageSize {
  return articlePageSizeSet.has(size);
}

export function isArticleOrder(order: string): order is ArticleOrder {
  return articleOrderSet.has(order as ArticleOrder);
}

export function isReaderLayout(layout: string): layout is ReaderLayout {
  return readerLayoutSet.has(layout as ReaderLayout);
}

export function isAutoMarkRead(value: string): value is AutoMarkRead {
  return autoMarkReadSet.has(value as AutoMarkRead);
}

export function isMarkReadMode(value: string): value is MarkReadMode {
  return markReadModeSet.has(value as MarkReadMode);
}
