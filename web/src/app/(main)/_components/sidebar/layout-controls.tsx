"use client";

import { Check, Settings } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { LOCALES, type Locale, locale, setLocale, t } from "@/i18n";
import { type FontKey, fontOptions } from "@/lib/fonts/registry";
import type { ContentLayout, NavbarStyle, SidebarCollapsible, SidebarVariant } from "@/lib/preferences/layout";
import {
  applyContentLayout,
  applyFont,
  applyNavbarStyle,
  applySidebarCollapsible,
  applySidebarVariant,
} from "@/lib/preferences/layout-utils";
import { PREFERENCE_DEFAULTS } from "@/lib/preferences/preferences-config";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import {
  type ResolvedThemeMode,
  THEME_PRESET_OPTIONS,
  type ThemeMode,
  type ThemePreset,
} from "@/lib/preferences/theme";
import { cn } from "@/lib/utils";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

const THEME_GROUPS = [
  { key: "neutral", label: "Neutral" },
  { key: "cool", label: "Cool" },
  { key: "warm", label: "Warm" },
] as const;

function ThemePresetGallery({
  value,
  resolvedThemeMode,
  onValueChange,
}: {
  value: ThemePreset;
  resolvedThemeMode: ResolvedThemeMode;
  onValueChange: (preset: ThemePreset) => void;
}) {
  return (
    <div className="space-y-2.5">
      {THEME_GROUPS.map((group) => {
        const options = THEME_PRESET_OPTIONS.filter((preset) => preset.group === group.key);
        if (options.length === 0) return null;
        return (
          <div key={group.key}>
            <p className="mb-1.5 font-medium text-[10px] text-muted-foreground uppercase tracking-[0.12em]">
              {t(group.label)}
            </p>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
              {options.map((preset) => {
                const selected = preset.value === value;
                const swatch = preset.preview[resolvedThemeMode];
                return (
                  <button
                    key={preset.value}
                    type="button"
                    aria-pressed={selected}
                    title={preset.label}
                    onClick={() => onValueChange(preset.value)}
                    className={cn(
                      "group relative flex min-w-0 flex-col gap-1.5 rounded-lg border p-1.5 text-left outline-none transition-[border-color,background-color,box-shadow] focus-visible:ring-2 focus-visible:ring-ring/40",
                      selected
                        ? "border-primary bg-primary/5 ring-2 ring-primary/20"
                        : "border-border/80 hover:border-foreground/20 hover:bg-muted/40",
                    )}
                  >
                    <span
                      aria-hidden
                      className="relative block h-12 overflow-hidden rounded-md border"
                      style={{ backgroundColor: swatch.background, borderColor: swatch.border }}
                    >
                      <span
                        className="absolute inset-y-1.5 left-1.5 w-5 rounded-sm"
                        style={{ backgroundColor: swatch.sidebar }}
                      >
                        <span
                          className="absolute inset-x-0.5 top-1 h-1 rounded-[1px]"
                          style={{ backgroundColor: swatch.sidebarAccent }}
                        />
                      </span>
                      <span
                        className="absolute top-1.5 right-2 left-8 h-1.5 rounded-full opacity-75"
                        style={{ backgroundColor: swatch.foreground }}
                      />
                      <span
                        className="absolute top-4 right-5 left-8 h-1.5 rounded-full opacity-20"
                        style={{ backgroundColor: swatch.foreground }}
                      />
                      <span
                        className="absolute bottom-1.5 left-8 h-3.5 w-8 rounded-sm border"
                        style={{ backgroundColor: swatch.card, borderColor: swatch.border }}
                      />
                      <span
                        className="absolute right-2 bottom-1.5 size-3.5 rounded-full"
                        style={{ backgroundColor: swatch.primary }}
                      />
                    </span>
                    <span className="flex min-w-0 items-center gap-1">
                      <span className="truncate font-medium text-[11px] leading-none">{preset.label}</span>
                      {selected ? <Check className="ml-auto size-3 shrink-0 text-primary" /> : null}
                    </span>
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function LayoutControls() {
  const themeMode = usePreferencesStore((s) => s.themeMode);
  const resolvedThemeMode = usePreferencesStore((s) => s.resolvedThemeMode);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);
  const themePreset = usePreferencesStore((s) => s.themePreset);
  const setThemePreset = usePreferencesStore((s) => s.setThemePreset);
  const contentLayout = usePreferencesStore((s) => s.contentLayout);
  const setContentLayout = usePreferencesStore((s) => s.setContentLayout);
  const navbarStyle = usePreferencesStore((s) => s.navbarStyle);
  const setNavbarStyle = usePreferencesStore((s) => s.setNavbarStyle);
  const variant = usePreferencesStore((s) => s.sidebarVariant);
  const setSidebarVariant = usePreferencesStore((s) => s.setSidebarVariant);
  const collapsible = usePreferencesStore((s) => s.sidebarCollapsible);
  const setSidebarCollapsible = usePreferencesStore((s) => s.setSidebarCollapsible);
  const font = usePreferencesStore((s) => s.font);
  const setFont = usePreferencesStore((s) => s.setFont);

  const onThemePresetChange = (preset: ThemePreset) => {
    setThemePreset(preset);
    void persistPreference("theme_preset", preset);
  };

  const onThemeModeChange = (mode: ThemeMode | "") => {
    if (!mode) return;
    setThemeMode(mode);
    void persistPreference("theme_mode", mode);
  };

  const onContentLayoutChange = (layout: ContentLayout | "") => {
    if (!layout) return;
    applyContentLayout(layout);
    setContentLayout(layout);
    void persistPreference("content_layout", layout);
  };

  const onNavbarStyleChange = (style: NavbarStyle | "") => {
    if (!style) return;
    applyNavbarStyle(style);
    setNavbarStyle(style);
    void persistPreference("navbar_style", style);
  };

  const onSidebarStyleChange = (value: SidebarVariant | "") => {
    if (!value) return;
    setSidebarVariant(value);
    applySidebarVariant(value);
    void persistPreference("sidebar_variant", value);
  };

  const onSidebarCollapseModeChange = (value: SidebarCollapsible | "") => {
    if (!value) return;
    setSidebarCollapsible(value);
    applySidebarCollapsible(value);
    void persistPreference("sidebar_collapsible", value);
  };

  const onFontChange = (value: FontKey | "") => {
    if (!value) return;
    applyFont(value);
    setFont(value);
    void persistPreference("font", value);
  };

  const handleRestore = () => {
    onThemePresetChange(PREFERENCE_DEFAULTS.theme_preset);
    onThemeModeChange(PREFERENCE_DEFAULTS.theme_mode);
    onContentLayoutChange(PREFERENCE_DEFAULTS.content_layout);
    onNavbarStyleChange(PREFERENCE_DEFAULTS.navbar_style);
    onSidebarStyleChange(PREFERENCE_DEFAULTS.sidebar_variant);
    onSidebarCollapseModeChange(PREFERENCE_DEFAULTS.sidebar_collapsible);
    onFontChange(PREFERENCE_DEFAULTS.font);
  };

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button
          size="icon"
          variant="ghost"
          aria-label={t("Preferences")}
          className="text-muted-foreground hover:text-foreground"
        >
          <Settings />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" collisionPadding={12} className="w-[min(30rem,calc(100vw-1.5rem))] p-0">
        <div className="flex max-h-[min(78dvh,44rem)] flex-col gap-5 overflow-y-auto p-4">
          <div className="space-y-1.5">
            <h4 className="font-medium text-sm leading-none">{t("Preferences")}</h4>
            <p className="text-muted-foreground text-xs">{t("Customize your dashboard layout preferences.")}</p>
          </div>
          <div className="space-y-3 **:data-[slot=toggle-group]:w-full **:data-[slot=toggle-group-item]:flex-1 **:data-[slot=toggle-group-item]:text-xs">
            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Language")}</Label>
              <Select value={locale} onValueChange={(v: string) => v && setLocale(v as Locale)}>
                <SelectTrigger size="sm" className="w-full text-xs" aria-label={t("Language")}>
                  <SelectValue placeholder={t("Language")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {LOCALES.map((l) => (
                      <SelectItem key={l.code} className="text-xs" value={l.code}>
                        {l.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Theme Preset")}</Label>
              <ThemePresetGallery
                value={themePreset}
                resolvedThemeMode={resolvedThemeMode}
                onValueChange={onThemePresetChange}
              />
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Fonts")}</Label>
              <Select value={font} onValueChange={onFontChange}>
                <SelectTrigger size="sm" className="w-full text-xs">
                  <SelectValue placeholder={t("Select font")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {fontOptions.map((font) => (
                      <SelectItem key={font.key} className="text-xs" value={font.key}>
                        {font.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Theme Mode")}</Label>
              <ToggleGroup
                size="sm"
                spacing={0}
                variant="outline"
                type="single"
                value={themeMode}
                onValueChange={onThemeModeChange}
              >
                <ToggleGroupItem value="light" aria-label={t("Light")}>
                  {t("Light")}
                </ToggleGroupItem>
                <ToggleGroupItem value="dark" aria-label={t("Dark")}>
                  {t("Dark")}
                </ToggleGroupItem>
                <ToggleGroupItem value="system" aria-label={t("System")}>
                  {t("System")}
                </ToggleGroupItem>
              </ToggleGroup>
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Page Layout")}</Label>
              <ToggleGroup
                size="sm"
                spacing={0}
                variant="outline"
                type="single"
                value={contentLayout}
                onValueChange={onContentLayoutChange}
              >
                <ToggleGroupItem value="centered" aria-label={t("Centered")}>
                  {t("Centered")}
                </ToggleGroupItem>
                <ToggleGroupItem value="full-width" aria-label={t("Full Width")}>
                  {t("Full Width")}
                </ToggleGroupItem>
              </ToggleGroup>
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Navbar Behavior")}</Label>
              <ToggleGroup
                size="sm"
                spacing={0}
                variant="outline"
                type="single"
                value={navbarStyle}
                onValueChange={onNavbarStyleChange}
              >
                <ToggleGroupItem value="sticky" aria-label={t("Sticky")}>
                  {t("Sticky")}
                </ToggleGroupItem>
                <ToggleGroupItem value="scroll" aria-label={t("Scroll")}>
                  {t("Scroll")}
                </ToggleGroupItem>
              </ToggleGroup>
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Sidebar Style")}</Label>
              <ToggleGroup
                size="sm"
                spacing={0}
                variant="outline"
                type="single"
                value={variant}
                onValueChange={onSidebarStyleChange}
              >
                <ToggleGroupItem value="inset" aria-label={t("Inset")}>
                  {t("Inset")}
                </ToggleGroupItem>
                <ToggleGroupItem value="sidebar" aria-label={t("Sidebar")}>
                  {t("Sidebar")}
                </ToggleGroupItem>
                <ToggleGroupItem value="floating" aria-label={t("Floating")}>
                  {t("Floating")}
                </ToggleGroupItem>
              </ToggleGroup>
            </div>

            <div className="space-y-1">
              <Label className="font-medium text-xs">{t("Sidebar Collapse Mode")}</Label>
              <ToggleGroup
                size="sm"
                spacing={0}
                variant="outline"
                type="single"
                value={collapsible}
                onValueChange={onSidebarCollapseModeChange}
              >
                <ToggleGroupItem value="icon" aria-label={t("Icon")}>
                  {t("Icon")}
                </ToggleGroupItem>
                <ToggleGroupItem value="offcanvas" aria-label={t("OffCanvas")}>
                  {t("OffCanvas")}
                </ToggleGroupItem>
              </ToggleGroup>
            </div>

            <Button type="button" size="sm" variant="outline" className="w-full text-xs" onClick={handleRestore}>
              {t("Restore Defaults")}
            </Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
