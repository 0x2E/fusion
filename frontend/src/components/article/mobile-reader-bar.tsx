import {
  ChevronLeft,
  ChevronRight,
  Circle,
  CircleCheck,
  ExternalLink,
  Star,
} from "lucide-react";
import type { AutoMarkReadCountdown } from "@/hooks/use-auto-mark-read";
import { ReadCountdownIcon } from "@/components/article/read-countdown-icon";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";

interface MobileReaderBarProps {
  unread: boolean;
  canToggleRead: boolean;
  countdown: AutoMarkReadCountdown | null;
  starred: boolean;
  link: string | null;
  hasPrevious: boolean;
  hasNext: boolean;
  onPrevious: () => void;
  onNext: () => void;
  onToggleRead: () => void;
  onToggleStar: () => void;
}

/**
 * Reader controls for phones. The drawer's top header is out of thumb reach
 * and its bottom footer would eat a strip of the narrow reading area, so the
 * bar floats over the text instead and the article keeps bottom padding for
 * the lines it covers.
 */
export function MobileReaderBar({
  unread,
  canToggleRead,
  countdown,
  starred,
  link,
  hasPrevious,
  hasNext,
  onPrevious,
  onNext,
  onToggleRead,
  onToggleStar,
}: MobileReaderBarProps) {
  const { t } = useI18n();
  const cell =
    "flex h-12 flex-1 items-center justify-center rounded-xl text-muted-foreground active:bg-muted disabled:opacity-40";

  return (
    <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 px-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
      <div className="pointer-events-auto flex items-center rounded-2xl bg-popover/90 p-1 shadow-lg ring-1 ring-border backdrop-blur-md">
        <button
          type="button"
          onClick={onPrevious}
          disabled={!hasPrevious}
          aria-label={t("common.previous")}
          className={cell}
        >
          <ChevronLeft className="h-5 w-5" />
        </button>
        <button
          type="button"
          onClick={onToggleRead}
          disabled={!canToggleRead}
          aria-label={
            unread ? t("article.action.markRead") : t("article.action.markUnread")
          }
          className={cell}
        >
          {countdown ? (
            <ReadCountdownIcon countdown={countdown} />
          ) : unread ? (
            <Circle className="h-5 w-5" />
          ) : (
            <CircleCheck className="h-5 w-5 text-primary" />
          )}
        </button>
        <button
          type="button"
          onClick={onToggleStar}
          aria-label={
            starred ? t("article.action.unstar") : t("article.action.star")
          }
          className={cell}
        >
          <Star
            className={cn("h-5 w-5", starred && "fill-current text-amber-500")}
          />
        </button>
        {link ? (
          <a
            href={link}
            target="_blank"
            rel="noopener noreferrer"
            aria-label={t("article.action.original")}
            className={cell}
          >
            <ExternalLink className="h-5 w-5" />
          </a>
        ) : (
          <button
            type="button"
            disabled
            aria-label={t("article.action.original")}
            className={cell}
          >
            <ExternalLink className="h-5 w-5" />
          </button>
        )}
        <button
          type="button"
          onClick={onNext}
          disabled={!hasNext}
          aria-label={t("common.next")}
          className={cell}
        >
          <ChevronRight className="h-5 w-5" />
        </button>
      </div>
    </div>
  );
}
