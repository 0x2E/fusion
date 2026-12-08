import { useCallback, useState } from "react";
import { useTheme } from "next-themes";
import { toast } from "sonner";
import { Bug, Download, Info, Keyboard, Settings as SettingsIcon } from "lucide-react";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { Button, buttonVariants } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  autoMarkReadOptions,
  articlePageSizeOptions,
  supportedLocales,
  usePreferencesStore,
  useUIStore,
} from "@/store";
import { usePWAInstall } from "@/hooks/use-pwa-install";
import { localeLabels, useI18n } from "@/lib/i18n";
import { ensureLocaleMessages } from "@/lib/i18n/messages";
import { APIError, settingsAPI, type UpdateSettingsRequest } from "@/lib/api";
import { waitForSettingsSeed } from "@/lib/settings-sync";
import type { AppLocale } from "@/store/preferences";
import { cn } from "@/lib/utils";

function GithubIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" className={className} aria-hidden="true">
      <path d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12" />
    </svg>
  );
}

type SettingsTab = "general" | "about";

// Module scope so the counters survive unmounting a tab or the dialog
// itself: a late-failing save from an old mount must not revert a newer
// change made on a new one.
const changeGenerations = {
  locale: 0,
  pageSize: 0,
  theme: 0,
  autoMarkRead: 0,
  showOnlyUnreadFeeds: 0,
};

function beginChange(field: keyof typeof changeGenerations): number {
  return ++changeGenerations[field];
}

// Applies the change locally right away and persists just that key. The
// generation (taken synchronously when the user makes the change) ensures a
// stale in-flight save (awaited catalog load, seed, or slow PATCH) neither
// sends nor errors after a newer change has superseded it. On a failed save
// the caller's revert runs; a 401 is already being handled by the global
// interceptor.
function useApplySetting() {
  const { t } = useI18n();

  return useCallback(
    async (
      field: keyof typeof changeGenerations,
      generation: number,
      patch: UpdateSettingsRequest,
      apply: () => void,
      revert: () => void,
    ) => {
      apply();
      try {
        // Let a first-load seed finish first so it cannot land on top of
        // this change; a superseded change skips the request entirely.
        await waitForSettingsSeed();
        if (changeGenerations[field] !== generation) {
          return;
        }
        await settingsAPI.update(patch);
      } catch (error) {
        if (error instanceof APIError && error.status === 401) {
          return;
        }
        if (changeGenerations[field] !== generation) {
          return;
        }
        revert();
        toast.error(t("settings.syncFailed"));
      }
    },
    [t],
  );
}

interface NavItemProps {
  icon: React.ReactNode;
  label: string;
  active: boolean;
  onClick: () => void;
}

function NavItem({ icon, label, active, onClick }: NavItemProps) {
  return (
    <button
      onClick={onClick}
      className={cn(
        "flex items-center gap-2 rounded-md px-3 py-2 text-sm transition-colors sm:w-full sm:gap-2.5 sm:px-2",
        active
          ? "bg-accent font-medium text-foreground"
          : "text-muted-foreground hover:bg-accent/50 hover:text-foreground",
      )}
    >
      {icon}
      <span className="whitespace-nowrap">{label}</span>
    </button>
  );
}

// One flat pane while the preference count is small; split into named
// clusters (e.g. Appearance / Reading) only once a cluster has enough rows
// to carry its own tab (~5), not before.
function GeneralContent() {
  const { t } = useI18n();
  const { theme, setTheme } = useTheme();
  const setSettingsOpen = useUIStore((s) => s.setSettingsOpen);
  const setShortcutsOpen = useUIStore((s) => s.setShortcutsOpen);
  const {
    locale,
    articlePageSize,
    autoMarkRead,
    showOnlyUnreadFeeds,
    setLocale,
    setArticlePageSize,
    setAutoMarkRead,
    setShowOnlyUnreadFeeds,
  } = usePreferencesStore();
  const applySetting = useApplySetting();

  const localeItems = supportedLocales.map((localeCode) => ({
    value: localeCode,
    label: localeLabels[localeCode] ?? localeCode,
  }));
  const articlePageSizeItems = articlePageSizeOptions.map((size) => ({
    value: size.toString(),
    label: String(size),
  }));
  const autoMarkReadItems = autoMarkReadOptions.map((option) => ({
    value: option,
    label:
      option === "off"
        ? t("settings.autoMarkRead.off")
        : option === "open"
          ? t("settings.autoMarkRead.open")
          : t("settings.autoMarkRead.afterSeconds", {
              seconds: Number.parseInt(option, 10),
            }),
  }));
  const themeItems = [
    { value: "light", label: t("settings.theme.light") },
    { value: "dark", label: t("settings.theme.dark") },
    { value: "system", label: t("settings.theme.system") },
  ];

  return (
    <div className="space-y-5">
      {/* Language */}
      <div className="flex items-center justify-between">
        <div className="space-y-1">
          <p className="text-sm font-medium">{t("settings.language.label")}</p>
          <p className="text-[13px] text-muted-foreground">
            {t("settings.language.description")}
          </p>
        </div>
        <Select
          items={localeItems}
          value={locale}
          onValueChange={(v) => {
            if (!v) return;
            const previous = locale;
            // Take the generation synchronously so it also covers the
            // catalog wait, not just the save.
            const generation = beginChange("locale");
            // Load the catalog first so the switch does not flash English; a
            // failed load applies (and saves) nothing.
            ensureLocaleMessages(v as AppLocale)
              .then(() => {
                if (changeGenerations.locale !== generation) {
                  return;
                }
                void applySetting(
                  "locale",
                  generation,
                  { locale: v },
                  () => setLocale(v),
                  () => setLocale(previous),
                );
              })
              .catch(() => {
                if (changeGenerations.locale === generation) {
                  toast.error(t("settings.syncFailed"));
                }
              });
          }}
        >
          <SelectTrigger className="w-auto gap-2 border-border">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {localeItems.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* Theme */}
      <div className="flex items-center justify-between">
        <div className="space-y-1">
          <p className="text-sm font-medium">{t("settings.theme.label")}</p>
          <p className="text-[13px] text-muted-foreground">
            {t("settings.theme.description")}
          </p>
        </div>
        <Select
          items={themeItems}
          value={theme}
          onValueChange={(v) => {
            if (!v) return;
            void applySetting(
              "theme",
              beginChange("theme"),
              { theme: v },
              () => setTheme(v),
              // A failed save deliberately keeps the pick: next-themes has
              // already persisted it, and reverting would write the implicit
              // default ("system") into storage, which the sync would later
              // upload as if the user had chosen it. The kept pick is only
              // retried while the server theme is null — a non-null server
              // theme still wins on the next load.
              () => {},
            );
          }}
        >
          <SelectTrigger className="w-auto gap-2 border-border">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {themeItems.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* Articles per load */}
      <div className="flex items-center justify-between">
        <div className="space-y-1">
          <p className="text-sm font-medium">
            {t("settings.articlePageSize.label")}
          </p>
          <p className="text-[13px] text-muted-foreground">
            {t("settings.articlePageSize.description")}
          </p>
        </div>
        <Select
          items={articlePageSizeItems}
          value={articlePageSize.toString()}
          onValueChange={(value) => {
            if (!value) return;
            const parsed = Number.parseInt(value, 10);
            if (Number.isNaN(parsed)) return;
            const previous = articlePageSize;
            void applySetting(
              "pageSize",
              beginChange("pageSize"),
              { article_page_size: parsed },
              () => setArticlePageSize(parsed),
              () => setArticlePageSize(previous),
            );
          }}
        >
          <SelectTrigger className="w-auto gap-2 border-border">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {articlePageSizeItems.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* Auto mark as read */}
      <div className="flex items-center justify-between gap-6">
        <div className="min-w-0 space-y-1">
          <p className="text-sm font-medium">
            {t("settings.autoMarkRead.label")}
          </p>
          <p className="text-[13px] text-muted-foreground">
            {t("settings.autoMarkRead.description")}
          </p>
        </div>
        <Select
          items={autoMarkReadItems}
          value={autoMarkRead}
          onValueChange={(v) => {
            if (!v) return;
            const previous = autoMarkRead;
            void applySetting(
              "autoMarkRead",
              beginChange("autoMarkRead"),
              { auto_mark_read: v },
              () => setAutoMarkRead(v),
              () => setAutoMarkRead(previous),
            );
          }}
        >
          <SelectTrigger className="w-auto gap-2 border-border">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {autoMarkReadItems.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* Sidebar unread filter */}
      <div className="flex items-center justify-between gap-6">
        <div className="min-w-0 space-y-1">
          <label
            htmlFor="settings-show-only-unread-feeds"
            className="text-sm font-medium"
          >
            {t("settings.showOnlyUnreadFeeds.label")}
          </label>
          <p className="text-[13px] text-muted-foreground">
            {t("settings.showOnlyUnreadFeeds.description")}
          </p>
        </div>
        <Switch
          id="settings-show-only-unread-feeds"
          checked={showOnlyUnreadFeeds}
          onCheckedChange={(checked) => {
            const previous = showOnlyUnreadFeeds;
            void applySetting(
              "showOnlyUnreadFeeds",
              beginChange("showOnlyUnreadFeeds"),
              { show_only_unread_feeds: checked },
              () => setShowOnlyUnreadFeeds(checked),
              () => setShowOnlyUnreadFeeds(previous),
            );
          }}
        />
      </div>

      {/* Keyboard shortcuts */}
      <div className="flex items-center justify-between">
        <div className="space-y-1">
          <p className="text-sm font-medium">{t("settings.shortcuts.label")}</p>
          <p className="text-[13px] text-muted-foreground">
            {t("settings.shortcuts.description")}
          </p>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            setSettingsOpen(false);
            setShortcutsOpen(true);
          }}
        >
          <Keyboard className="h-4 w-4" />
          {t("settings.shortcuts.open")}
        </Button>
      </div>
    </div>
  );
}

function AboutContent() {
  const { t } = useI18n();
  const { isInstallAvailable, promptInstall } = usePWAInstall();
  const [isInstalling, setIsInstalling] = useState(false);

  const handleInstall = async () => {
    setIsInstalling(true);
    try {
      const isInstalled = await promptInstall();
      if (!isInstalled) {
        toast.info(t("settings.installCancelled"));
      }
    } finally {
      setIsInstalling(false);
    }
  };

  return (
    <div className="flex h-full flex-col items-center justify-center gap-4 pb-8">
      <img
        src="/icon-96.png"
        alt={t("common.fusionLogo")}
        width={64}
        height={64}
        className="h-16 w-16 rounded-2xl"
      />
      <div className="text-center">
        <h3 className="text-xl font-semibold">Fusion</h3>
        <p className="mt-1 text-xs text-muted-foreground">{__APP_VERSION__}</p>
        <p className="mt-1.5 text-sm text-muted-foreground">
          {t("settings.about.description")}
        </p>
      </div>
      <div className="flex gap-2">
        {isInstallAvailable && (
          <Button
            variant="default"
            size="sm"
            onClick={() => {
              void handleInstall();
            }}
            disabled={isInstalling}
          >
            <Download className="h-4 w-4" />
            {isInstalling
              ? t("settings.about.installing")
              : t("settings.about.install")}
          </Button>
        )}
        <a
          href="https://github.com/0x2e/fusion"
          target="_blank"
          rel="noopener noreferrer"
          className={buttonVariants({ variant: "outline", size: "sm" })}
        >
          <GithubIcon className="h-4 w-4" />
          {t("settings.about.github")}
        </a>
        <a
          href="https://github.com/0x2e/fusion/issues"
          target="_blank"
          rel="noopener noreferrer"
          className={buttonVariants({ variant: "outline", size: "sm" })}
        >
          <Bug className="h-4 w-4" />
          {t("settings.about.reportIssue")}
        </a>
      </div>
      <p className="mt-auto text-xs text-muted-foreground">
        {t("settings.about.license")}
      </p>
    </div>
  );
}

export function SettingsDialog() {
  const { t } = useI18n();
  const { isSettingsOpen, setSettingsOpen } = useUIStore();
  const [activeTab, setActiveTab] = useState<SettingsTab>("general");

  const tabTitles: Record<SettingsTab, string> = {
    general: t("settings.tab.general"),
    about: t("settings.tab.about"),
  };

  return (
    <Dialog open={isSettingsOpen} onOpenChange={setSettingsOpen}>
      <DialogContent className="flex max-h-[85vh] flex-col sm:flex-row h-auto sm:h-[560px] sm:max-w-4xl gap-0 overflow-hidden p-0">
        {/* Sidebar (desktop) / Tab bar (mobile) */}
        <div className="flex shrink-0 flex-row border-b border-border bg-muted/30 px-3 pt-3 sm:w-[200px] sm:flex-col sm:border-b-0 sm:border-r sm:pt-4">
          <h2 className="hidden px-2 text-sm font-semibold sm:block">
            {t("common.settings")}
          </h2>
          <nav className="flex gap-0.5 sm:mt-2 sm:flex-col">
            <NavItem
              icon={<SettingsIcon className="h-4 w-4" />}
              label={t("settings.tab.general")}
              active={activeTab === "general"}
              onClick={() => setActiveTab("general")}
            />
            <NavItem
              icon={<Info className="h-4 w-4" />}
              label={t("settings.tab.about")}
              active={activeTab === "about"}
              onClick={() => setActiveTab("about")}
            />
          </nav>
        </div>

        {/* Content */}
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden p-5 sm:p-6">
          <h2 className="mb-4 shrink-0 text-lg font-semibold sm:mb-6">
            {tabTitles[activeTab]}
          </h2>

          <div className="flex-1 overflow-y-auto">
            {activeTab === "general" && <GeneralContent />}
            {activeTab === "about" && <AboutContent />}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
