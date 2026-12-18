"use client";

import { Moon, Sun } from "lucide-react";

import { Button } from "@/components/ui/button";
import { t } from "@/i18n";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

export function ThemeSwitcher() {
  const resolvedThemeMode = usePreferencesStore((s) => s.resolvedThemeMode);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);
  const nextThemeMode = resolvedThemeMode === "dark" ? "light" : "dark";
  const label = t("Switch to {theme} mode", {
    theme: t(nextThemeMode === "dark" ? "Dark" : "Light"),
  });

  const toggleTheme = () => {
    setThemeMode(nextThemeMode);
    void persistPreference("theme_mode", nextThemeMode);
  };

  return (
    <Button
      size="icon"
      variant="ghost"
      className="text-muted-foreground hover:text-foreground"
      onClick={toggleTheme}
      aria-label={label}
      title={label}
    >
      {nextThemeMode === "light" ? <Sun /> : <Moon />}
    </Button>
  );
}
