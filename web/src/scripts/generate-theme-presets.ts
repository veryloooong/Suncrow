/**
 * Script: generate-theme-presets.ts
 *
 * Scans /styles/presets for theme definitions and extracts the palette metadata
 * used by the theme picker: label, value, group, primary colours and a small
 * set of concrete preview tokens for light and dark mode.
 *
 * Usage:
 * - After adding or editing a preset:
 *     npm run generate:presets
 * - In verification:
 *     npm run check:themes
 */

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

type ThemeGroup = "neutral" | "cool" | "warm";

type PreviewTokens = {
  background: string;
  card: string;
  foreground: string;
  primary: string;
  sidebar: string;
  sidebarAccent: string;
  border: string;
};

const presetDir = path.resolve(__dirname, "../styles/presets");
const outputPath = path.resolve(__dirname, "../lib/preferences/theme.ts");
const globalStylesPath = path.resolve(__dirname, "../app/globals.css");
const checkOnly = process.argv.includes("--check");

const GROUP_BY_VALUE: Record<string, ThemeGroup> = {
  default: "neutral",
  "suncrow-aurora": "cool",
  "suncrow-citrus": "warm",
  "suncrow-cyan": "cool",
  "suncrow-dawn": "warm",
  "suncrow-dusk": "cool",
  "suncrow-ember": "warm",
  "suncrow-gold": "warm",
  "suncrow-iris": "cool",
  "suncrow-jade": "cool",
  "suncrow-signal": "warm",
};

const GROUP_ORDER: Record<ThemeGroup, number> = {
  neutral: 0,
  cool: 1,
  warm: 2,
};

const PREVIEW_KEYS: (keyof PreviewTokens)[] = [
  "background",
  "card",
  "foreground",
  "primary",
  "sidebar",
  "sidebarAccent",
  "border",
];

function extractBlock(content: string, selector: RegExp): string {
  const start = content.search(selector);
  if (start < 0) return "";
  const open = content.indexOf("{", start);
  if (open < 0) return "";

  let depth = 0;
  for (let index = open; index < content.length; index += 1) {
    if (content[index] === "{") depth += 1;
    if (content[index] !== "}") continue;
    depth -= 1;
    if (depth === 0) return content.slice(open + 1, index);
  }
  return "";
}

function parseTokens(block: string): Record<string, string> {
  const tokens: Record<string, string> = {};
  for (const match of block.matchAll(/--([\w-]+)\s*:\s*([^;]+);/g)) {
    tokens[match[1]] = match[2].trim().replace(/\s+/g, " ");
  }
  return tokens;
}

function resolveToken(tokens: Record<string, string>, key: string, seen = new Set<string>()): string {
  const value = tokens[key] ?? "";
  const reference = /^var\(--([\w-]+)\)$/.exec(value);
  if (!reference) return value;
  if (seen.has(key)) return "";
  seen.add(key);
  return resolveToken(tokens, reference[1], seen);
}

function pickPreview(tokens: Record<string, string>): PreviewTokens {
  return {
    background: resolveToken(tokens, "background"),
    card: resolveToken(tokens, "card"),
    foreground: resolveToken(tokens, "foreground"),
    primary: resolveToken(tokens, "primary"),
    sidebar: resolveToken(tokens, "sidebar"),
    sidebarAccent: resolveToken(tokens, "sidebar-accent"),
    border: resolveToken(tokens, "border"),
  };
}

function assertPreview(label: string, mode: "light" | "dark", preview: PreviewTokens) {
  for (const key of PREVIEW_KEYS) {
    const value = preview[key];
    if (!value) throw new Error(`${label} is missing ${mode} preview token: ${key}`);
    if (value.includes("var(")) {
      throw new Error(`${label} ${mode} preview token ${key} must resolve to a concrete value`);
    }
  }
}

if (!fs.existsSync(presetDir)) {
  console.error(`Preset directory not found at: ${presetDir}`);
  process.exit(1);
}

const files = fs
  .readdirSync(presetDir)
  .filter((file) => file.endsWith(".css"))
  .sort();

if (files.length === 0) {
  console.warn("No preset CSS files found. Only the default preset will be included.");
}

const seenValues = new Set<string>(["default"]);
const seenLabels = new Set<string>(["Suncrow Mono"]);

const presets = files.map((file) => {
  const content = fs.readFileSync(path.join(presetDir, file), "utf8");
  const label = /label:\s*(.+)/.exec(content)?.[1]?.trim();
  const value = /value:\s*(.+)/.exec(content)?.[1]?.trim();
  if (!label || !value) throw new Error(`${file} must declare both 'label:' and 'value:' metadata`);
  if (file !== `${value}.css`) {
    throw new Error(`${file} declares value '${value}', expected filename '${value}.css'`);
  }
  if (seenValues.has(value)) throw new Error(`Duplicate theme value: ${value}`);
  if (seenLabels.has(label)) throw new Error(`Duplicate theme label: ${label}`);
  seenValues.add(value);
  seenLabels.add(label);

  const group = GROUP_BY_VALUE[value];
  if (!group) throw new Error(`Theme '${value}' has no group; add it to GROUP_BY_VALUE in the generator`);

  const light = parseTokens(extractBlock(content, /^:root\[data-theme-preset=/m));
  const dark = parseTokens(extractBlock(content, /^\.dark:root\[data-theme-preset=/m));
  const primary = { light: resolveToken(light, "primary"), dark: resolveToken(dark, "primary") };
  if (!primary.light || !primary.dark) {
    throw new Error(`${file} is missing --primary in its light or dark block`);
  }

  const preview = { light: pickPreview(light), dark: pickPreview(dark) };
  assertPreview(label, "light", preview.light);
  assertPreview(label, "dark", preview.dark);

  return { label, value, group, primary, preview };
});

const globalContent = fs.readFileSync(globalStylesPath, "utf8");
const defaultLight = parseTokens(extractBlock(globalContent, /^:root\s*\{/m));
const defaultDark = parseTokens(extractBlock(globalContent, /^\.dark\s*\{/m));
const defaultPrimary = {
  light: resolveToken(defaultLight, "primary"),
  dark: resolveToken(defaultDark, "primary"),
};
if (!defaultPrimary.light || !defaultPrimary.dark) {
  throw new Error("globals.css is missing --primary in its :root or .dark block");
}
const defaultPreview = { light: pickPreview(defaultLight), dark: pickPreview(defaultDark) };
assertPreview("Suncrow Mono", "light", defaultPreview.light);
assertPreview("Suncrow Mono", "dark", defaultPreview.dark);

presets.sort(
  (first, second) =>
    GROUP_ORDER[first.group] - GROUP_ORDER[second.group] || first.label.localeCompare(second.label, "en"),
);
presets.unshift({
  label: "Suncrow Mono",
  value: "default",
  group: "neutral",
  primary: defaultPrimary,
  preview: defaultPreview,
});

const generatedBlock = `// --- generated:themePresets:start ---

export const THEME_PRESET_OPTIONS = ${JSON.stringify(presets, null, 2)} as const;

export const THEME_PRESET_VALUES = THEME_PRESET_OPTIONS.map((p) => p.value);

export type ThemePreset = (typeof THEME_PRESET_OPTIONS)[number]["value"];

// --- generated:themePresets:end ---`;

const fileContent = fs.readFileSync(outputPath, "utf8");
const markerPattern = /\/\/ --- generated:themePresets:start ---[\s\S]*?\/\/ --- generated:themePresets:end ---/;
if (!markerPattern.test(fileContent)) {
  throw new Error(`Generated block markers were not found in ${outputPath}`);
}
const updated = fileContent.replace(markerPattern, generatedBlock);

function main() {
  const biomeBin = require.resolve("@biomejs/biome/bin/biome");
  const formatted = execFileSync(process.execPath, [biomeBin, "format", "--stdin-file-path", outputPath], {
    input: updated,
    encoding: "utf8",
  });

  if (formatted === fileContent) {
    console.log("Theme presets are up to date");
    return;
  }

  if (checkOnly) {
    console.error("theme.ts is out of date. Run 'npm run generate:presets'.");
    process.exit(1);
  }

  fs.writeFileSync(outputPath, formatted);
  console.log("theme.ts updated with theme preset metadata");
}

try {
  main();
} catch (err) {
  console.error("Unexpected error while generating theme presets:", err);
  process.exit(1);
}
