import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";
import DOMPurify from "dompurify";
import { getPreferredLocale } from "@/store/preferences";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function unixToDate(timestamp: number): Date {
  return new Date(timestamp * 1000);
}

export function getDomain(url: string): string {
  try {
    return new URL(url).hostname;
  } catch {
    return url;
  }
}

export function formatDate(timestamp: number): string {
  const date = unixToDate(timestamp);
  const locale = getPreferredLocale();
  const now = new Date();
  const diff = now.getTime() - date.getTime();
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });

  const minutes = Math.floor(diff / 60000);
  const hours = Math.floor(diff / 3600000);
  const days = Math.floor(diff / 86400000);

  if (minutes < 1) return rtf.format(0, "second");
  if (minutes < 60) return rtf.format(-minutes, "minute");
  if (hours < 24) return rtf.format(-hours, "hour");
  if (days < 7) return rtf.format(-days, "day");

  return date.toLocaleDateString(locale);
}

export function extractSummary(html: string, maxLength = 120): string {
  // Strip all HTML tags to get plain text
  const clean = DOMPurify.sanitize(html, { ALLOWED_TAGS: [] });
  // Normalize whitespace
  const text = clean.replace(/\s+/g, " ").trim();
  if (text.length <= maxLength) return text;
  // Truncate and add ellipsis
  return text.slice(0, maxLength).trimEnd() + "…";
}
