"use client";

import * as React from "react";

import { type Locale, locale } from "@/i18n";

export type FindingReportLanguage = "en" | "zh";
export type FindingReportLanguageMode = "auto" | FindingReportLanguage;

export function defaultFindingReportLanguage(activeLocale: Locale = locale): FindingReportLanguage {
  return activeLocale === "zh-CN" ? "zh" : "en";
}

export function resolveFindingReportLanguage(
  mode: FindingReportLanguageMode,
  activeLocale: Locale = locale,
): FindingReportLanguage {
  return mode === "auto" ? defaultFindingReportLanguage(activeLocale) : mode;
}

// The report language follows the interface by default. A manual choice is
// scoped to the currently viewed finding and never changes the global locale.
export function useFindingReportLanguage(resetKey: string) {
  const fallback = defaultFindingReportLanguage();
  const [selection, setSelection] = React.useState<{ key: string; mode: FindingReportLanguageMode }>({
    key: resetKey,
    mode: "auto",
  });
  const mode = selection.key === resetKey ? selection.mode : "auto";
  const language = mode === "auto" ? fallback : mode;

  const selectLanguage = React.useCallback(
    (next: string) => {
      if (next !== "en" && next !== "zh") return;
      setSelection({ key: resetKey, mode: next === fallback ? "auto" : next });
    },
    [fallback, resetKey],
  );

  const followInterface = React.useCallback(() => {
    setSelection({ key: resetKey, mode: "auto" });
  }, [resetKey]);

  return { language, mode, following: mode === "auto", selectLanguage, followInterface };
}
