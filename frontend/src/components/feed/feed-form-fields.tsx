import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { Group } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { formatInterval } from "@/lib/refresh-interval";

interface FeedNameFieldProps {
  id: string;
  value: string;
  onChange: (value: string) => void;
}

export function FeedNameField({ id, value, onChange }: FeedNameFieldProps) {
  const { t } = useI18n();

  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="text-[13px] font-medium">
        {t("feed.add.nameLabel")}
      </label>
      <Input
        id={id}
        name="feed-name"
        placeholder={t("feed.add.namePlaceholder")}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="h-10"
        autoComplete="off"
      />
    </div>
  );
}

interface FeedGroupFieldProps {
  labelId: string;
  groups: readonly Group[];
  value: string;
  onChange: (value: string) => void;
}

export function FeedGroupField({
  labelId,
  groups,
  value,
  onChange,
}: FeedGroupFieldProps) {
  const { t } = useI18n();
  const items = groups.map((group) => ({
    value: group.id.toString(),
    label: group.name,
  }));

  return (
    <div className="space-y-1.5">
      <label className="text-[13px] font-medium" id={labelId}>
        {t("feed.add.groupLabel")}
      </label>
      <Select
        items={items}
        value={value || null}
        onValueChange={(v) => {
          if (v) onChange(v);
        }}
      >
        <SelectTrigger className="h-10" aria-labelledby={labelId}>
          <SelectValue placeholder={t("feed.add.groupPlaceholder")} />
        </SelectTrigger>
        <SelectContent>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

interface FeedRefreshIntervalFieldProps {
  labelId: string;
  options: readonly number[];
  disabled: boolean;
  value: string;
  onChange: (value: string) => void;
}

export function FeedRefreshIntervalField({
  labelId,
  options,
  disabled,
  value,
  onChange,
}: FeedRefreshIntervalFieldProps) {
  const { t } = useI18n();
  const items = options.map((seconds) => ({
    value: seconds.toString(),
    label: formatInterval(seconds),
  }));

  return (
    <div className="space-y-1.5">
      <label className="text-[13px] font-medium" id={labelId}>
        {t("feed.add.refreshFrequencyLabel")}
      </label>
      <Select
        items={items}
        disabled={disabled}
        value={value}
        onValueChange={(v) => {
          if (v) onChange(v);
        }}
      >
        <SelectTrigger className="h-10" aria-labelledby={labelId}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

interface FeedProxyFieldProps {
  id: string;
  value: string;
  onChange: (value: string) => void;
}

export function FeedProxyField({ id, value, onChange }: FeedProxyFieldProps) {
  const { t } = useI18n();

  return (
    <>
      <label htmlFor={id} className="text-[13px] font-medium">
        {t("feed.add.proxyLabel")}
      </label>
      <Input
        id={id}
        name="feed-proxy"
        type="url"
        inputMode="url"
        placeholder={t("feed.add.proxyPlaceholder")}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="h-10"
        autoComplete="off"
        spellCheck={false}
      />
      <p className="text-xs text-muted-foreground">
        {t("feed.add.proxyHint")}
      </p>
    </>
  );
}
