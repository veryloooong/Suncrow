"use client";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { t } from "@/i18n";
import { cn } from "@/lib/utils";

import type { FindingReportLanguage } from "./finding-report-language";

export function FindingReportLanguageToggle({
  value,
  onValueChange,
  compact = false,
}: {
  value: FindingReportLanguage;
  onValueChange: (value: string) => void;
  compact?: boolean;
}) {
  const itemClass = cn(
    "min-w-0 rounded-[5px] border-0 bg-transparent font-medium text-[11px] text-muted-foreground shadow-none hover:bg-background/70 hover:text-foreground data-[state=on]:bg-background data-[state=on]:text-foreground data-[state=on]:shadow-sm",
    compact ? "h-5 rounded-[4px] px-2" : "h-6 px-2.5",
  );

  return (
    <ToggleGroup
      type="single"
      variant="default"
      size="sm"
      spacing={2}
      value={value}
      onValueChange={onValueChange}
      aria-label={t("Report language")}
      className="rounded-md bg-muted/60 p-0.5 ring-1 ring-border/70 ring-inset"
    >
      <ToggleGroupItem value="en" aria-label={t("English report")} className={itemClass}>
        EN
      </ToggleGroupItem>
      <ToggleGroupItem value="zh" aria-label={t("Chinese report")} className={itemClass}>
        中文
      </ToggleGroupItem>
    </ToggleGroup>
  );
}
