import { t } from "@/i18n";

export const THEME_MODE_OPTIONS = [
  { label: t("Light"), value: "light" },
  { label: t("Dark"), value: "dark" },
  { label: t("System"), value: "system" },
] as const;

export const THEME_MODE_VALUES = THEME_MODE_OPTIONS.map((o) => o.value);
export type ThemeMode = (typeof THEME_MODE_VALUES)[number];
export type ResolvedThemeMode = "light" | "dark";

// --- generated:themePresets:start ---

export const THEME_PRESET_OPTIONS = [
  {
    label: "Suncrow Mono",
    value: "default",
    group: "neutral",
    primary: {
      light: "oklch(0.205 0 0)",
      dark: "oklch(0.922 0 0)",
    },
    preview: {
      light: {
        background: "oklch(1 0 0)",
        card: "oklch(1 0 0)",
        foreground: "oklch(0.145 0 0)",
        primary: "oklch(0.205 0 0)",
        sidebar: "oklch(0.985 0 0)",
        sidebarAccent: "oklch(0.97 0 0)",
        border: "oklch(0.922 0 0)",
      },
      dark: {
        background: "oklch(0.145 0 0)",
        card: "oklch(0.205 0 0)",
        foreground: "oklch(0.985 0 0)",
        primary: "oklch(0.922 0 0)",
        sidebar: "oklch(0.205 0 0)",
        sidebarAccent: "oklch(0.269 0 0)",
        border: "oklch(1 0 0 / 10%)",
      },
    },
  },
  {
    label: "Suncrow Aurora",
    value: "suncrow-aurora",
    group: "cool",
    primary: {
      light: "#00685f",
      dark: "#54eccd",
    },
    preview: {
      light: {
        background: "#f3f8f9",
        card: "#ffffff",
        foreground: "#14252d",
        primary: "#00685f",
        sidebar: "#e8f2f3",
        sidebarAccent: "#ccefe8",
        border: "#b6cdd1",
      },
      dark: {
        background: "#0e181f",
        card: "#16252d",
        foreground: "#e8f6f3",
        primary: "#54eccd",
        sidebar: "#111f27",
        sidebarAccent: "#203f43",
        border: "#3f5861",
      },
    },
  },
  {
    label: "Suncrow Cyan",
    value: "suncrow-cyan",
    group: "cool",
    primary: {
      light: "#0b6982",
      dark: "#2dd4e8",
    },
    preview: {
      light: {
        background: "#f3f6f9",
        card: "#ffffff",
        foreground: "#0f172a",
        primary: "#0b6982",
        sidebar: "#fbfcfe",
        sidebarAccent: "#e8f4f7",
        border: "#e2e8f0",
      },
      dark: {
        background: "#070b0f",
        card: "#0d151c",
        foreground: "#e8eef4",
        primary: "#2dd4e8",
        sidebar: "#0a1118",
        sidebarAccent: "#102d37",
        border: "rgb(255 255 255 / 9%)",
      },
    },
  },
  {
    label: "Suncrow Dusk",
    value: "suncrow-dusk",
    group: "cool",
    primary: {
      light: "oklch(0.5 0.2 250)",
      dark: "oklch(0.78 0.14 250)",
    },
    preview: {
      light: {
        background: "#f5f4fa",
        card: "#fdfdff",
        foreground: "#1b1f36",
        primary: "oklch(0.5 0.2 250)",
        sidebar: "#f1f0f8",
        sidebarAccent: "#e4e2f6",
        border: "#dad9ea",
      },
      dark: {
        background: "#090a13",
        card: "#121424",
        foreground: "#ecebfa",
        primary: "oklch(0.78 0.14 250)",
        sidebar: "#0d0e1a",
        sidebarAccent: "#232345",
        border: "rgb(193 193 255 / 12%)",
      },
    },
  },
  {
    label: "Suncrow Iris",
    value: "suncrow-iris",
    group: "cool",
    primary: {
      light: "oklch(0.5106 0.2301 276.9656)",
      dark: "oklch(0.6801 0.1583 276.9349)",
    },
    preview: {
      light: {
        background: "oklch(0.9789 0.0082 121.6272)",
        card: "oklch(1 0 0)",
        foreground: "oklch(0 0 0)",
        primary: "oklch(0.5106 0.2301 276.9656)",
        sidebar: "oklch(0.9789 0.0082 121.6272)",
        sidebarAccent: "#e8e5ff",
        border: "oklch(0.84 0.025 278)",
      },
      dark: {
        background: "oklch(0.13 0.01 280)",
        card: "oklch(0.22 0.02 280)",
        foreground: "oklch(1 0 0)",
        primary: "oklch(0.6801 0.1583 276.9349)",
        sidebar: "oklch(0.12 0.01 280)",
        sidebarAccent: "#302c55",
        border: "oklch(1 0 0 / 14%)",
      },
    },
  },
  {
    label: "Suncrow Jade",
    value: "suncrow-jade",
    group: "cool",
    primary: {
      light: "#2e6b4e",
      dark: "#77c99c",
    },
    preview: {
      light: {
        background: "#f3f6f1",
        card: "#fcfffc",
        foreground: "#15251c",
        primary: "#2e6b4e",
        sidebar: "#eef4ed",
        sidebarAccent: "#dcecdf",
        border: "#d2e0d3",
      },
      dark: {
        background: "#08100c",
        card: "#101b15",
        foreground: "#e7f1e9",
        primary: "#77c99c",
        sidebar: "#0a130e",
        sidebarAccent: "#16352a",
        border: "rgb(183 240 207 / 11%)",
      },
    },
  },
  {
    label: "Suncrow Citrus",
    value: "suncrow-citrus",
    group: "warm",
    primary: {
      light: "oklch(0.64 0.17 36.44)",
      dark: "oklch(0.72 0.16 38)",
    },
    preview: {
      light: {
        background: "oklch(0.94 0 236.5)",
        card: "oklch(1 0 0)",
        foreground: "oklch(0.32 0 0)",
        primary: "oklch(0.64 0.17 36.44)",
        sidebar: "oklch(0.9 0 258.33)",
        sidebarAccent: "#f9e2d9",
        border: "oklch(0.9 0.01 247.88)",
      },
      dark: {
        background: "oklch(0.22 0.03 262.67)",
        card: "oklch(0.3 0.03 268.64)",
        foreground: "oklch(0.92 0 0)",
        primary: "oklch(0.72 0.16 38)",
        sidebar: "oklch(0.3 0.03 267.74)",
        sidebarAccent: "#3a211a",
        border: "oklch(0.38 0.03 269.73)",
      },
    },
  },
  {
    label: "Suncrow Dawn",
    value: "suncrow-dawn",
    group: "warm",
    primary: {
      light: "#a83252",
      dark: "#f29aaf",
    },
    preview: {
      light: {
        background: "#fbf6f3",
        card: "#fffdfc",
        foreground: "#2a171c",
        primary: "#a83252",
        sidebar: "#f8efed",
        sidebarAccent: "#f2dadb",
        border: "#e7d1cc",
      },
      dark: {
        background: "#120c0f",
        card: "#1c1318",
        foreground: "#f4e6e8",
        primary: "#f29aaf",
        sidebar: "#150e12",
        sidebarAccent: "#351d27",
        border: "rgb(255 194 204 / 12%)",
      },
    },
  },
  {
    label: "Suncrow Ember",
    value: "suncrow-ember",
    group: "warm",
    primary: {
      light: "#a33a22",
      dark: "#f0976b",
    },
    preview: {
      light: {
        background: "#f8f1eb",
        card: "#fffcf8",
        foreground: "#2a1712",
        primary: "#a33a22",
        sidebar: "#f4e8df",
        sidebarAccent: "#f2d9c9",
        border: "#e5d0c2",
      },
      dark: {
        background: "#100b09",
        card: "#1c130f",
        foreground: "#f5e8df",
        primary: "#f0976b",
        sidebar: "#130d0a",
        sidebarAccent: "#331b12",
        border: "rgb(255 194 158 / 12%)",
      },
    },
  },
  {
    label: "Suncrow Gold",
    value: "suncrow-gold",
    group: "warm",
    primary: {
      light: "#8a4f05",
      dark: "#e8ad58",
    },
    preview: {
      light: {
        background: "#f5eee3",
        card: "#fffdf9",
        foreground: "#251b0f",
        primary: "#8a4f05",
        sidebar: "#f0e4d0",
        sidebarAccent: "#f3ddb7",
        border: "#d9c39e",
      },
      dark: {
        background: "#070605",
        card: "#110e0a",
        foreground: "#f3eadc",
        primary: "#e8ad58",
        sidebar: "#0a0806",
        sidebarAccent: "#2a1c0d",
        border: "rgb(255 206 138 / 14%)",
      },
    },
  },
  {
    label: "Suncrow Signal",
    value: "suncrow-signal",
    group: "warm",
    primary: {
      light: "oklch(0.6489 0.237 26.9728)",
      dark: "oklch(0.7044 0.1872 23.1858)",
    },
    preview: {
      light: {
        background: "oklch(1 0 0)",
        card: "oklch(1 0 0)",
        foreground: "oklch(0 0 0)",
        primary: "oklch(0.6489 0.237 26.9728)",
        sidebar: "oklch(0.9551 0 0)",
        sidebarAccent: "#ffe1e1",
        border: "#d4d0cc",
      },
      dark: {
        background: "oklch(0 0 0)",
        card: "oklch(0.3211 0 0)",
        foreground: "oklch(1 0 0)",
        primary: "oklch(0.7044 0.1872 23.1858)",
        sidebar: "oklch(0 0 0)",
        sidebarAccent: "#3a1b1b",
        border: "rgb(255 255 255 / 16%)",
      },
    },
  },
] as const;

export const THEME_PRESET_VALUES = THEME_PRESET_OPTIONS.map((p) => p.value);

export type ThemePreset = (typeof THEME_PRESET_OPTIONS)[number]["value"];

// --- generated:themePresets:end ---

// The first four presets shipped with legacy cookie values. Keep reading them
// so a theme chosen before the rename survives the upgrade.
export const LEGACY_THEME_PRESET_VALUES: Record<string, ThemePreset> = {
  neon: "suncrow-aurora",
  tangerine: "suncrow-citrus",
  "soft-pop": "suncrow-iris",
  brutalist: "suncrow-signal",
};

export function normalizeThemePreset(value: string | null | undefined): string {
  if (!value) return value ?? "";
  return LEGACY_THEME_PRESET_VALUES[value] ?? value;
}

// Every registered preset shares the Suncrow family finish. Palette files own
// colour tokens; suncrow-family.css owns depth, navigation and control details.
export const SUNCROW_FAMILY_PRESETS: readonly ThemePreset[] = THEME_PRESET_VALUES;

export function themePresetFamily(value: string): "suncrow" | undefined {
  return (SUNCROW_FAMILY_PRESETS as readonly string[]).includes(value) ? "suncrow" : undefined;
}
