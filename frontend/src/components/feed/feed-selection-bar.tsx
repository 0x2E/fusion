import { FolderInput } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useI18n } from "@/lib/i18n";
import type { Group } from "@/lib/api";

interface FeedSelectionBarProps {
  selectedCount: number;
  groups: Group[];
  targetGroupId: string;
  isMoving: boolean;
  onTargetGroupChange: (groupId: string) => void;
  onMove: () => void;
  onCancel: () => void;
}

export function FeedSelectionBar({
  selectedCount,
  groups,
  targetGroupId,
  isMoving,
  onTargetGroupChange,
  onMove,
  onCancel,
}: FeedSelectionBarProps) {
  const { t } = useI18n();
  const groupItems = groups.map((group) => ({
    value: group.id.toString(),
    label: group.name,
  }));

  return (
    <div className="flex flex-wrap items-center gap-2 border-y bg-muted/40 px-4 py-2 sm:px-6">
      <span className="text-sm font-medium">
        {t("feeds.selection.count", { count: selectedCount })}
      </span>
      <div className="flex w-full items-center gap-2 sm:ml-auto sm:w-auto">
        <Select
          items={groupItems}
          value={targetGroupId || null}
          onValueChange={(value) => {
            if (value) onTargetGroupChange(value);
          }}
        >
          <SelectTrigger
            className="h-9 min-w-0 flex-1 sm:w-[200px]"
            aria-label={t("feeds.selection.targetGroup")}
          >
            <SelectValue placeholder={t("feeds.selection.targetPlaceholder")} />
          </SelectTrigger>
          <SelectContent>
            {groupItems.map((group) => (
              <SelectItem key={group.value} value={group.value}>
                {group.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Button
          size="sm"
          className="shrink-0"
          onClick={onMove}
          disabled={selectedCount === 0 || !targetGroupId || isMoving}
        >
          <FolderInput className="mr-1.5 h-3.5 w-3.5" />
          {t("feeds.selection.move")}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          className="shrink-0"
          onClick={onCancel}
          disabled={isMoving}
        >
          {t("common.cancel")}
        </Button>
      </div>
    </div>
  );
}
