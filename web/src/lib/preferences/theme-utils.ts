import { normalizeThemePreset, type ResolvedThemeMode, type ThemeMode, themePresetFamily } from "./theme";

let releaseTransitionsFrame: number | undefined;

function toRgbString(color: string): string | null {
  if (!color || color === "transparent" || color === "rgba(0, 0, 0, 0)") return null;
  const canvas = document.createElement("canvas");
  canvas.width = 1;
  canvas.height = 1;
  const context = canvas.getContext("2d", { willReadFrequently: true });
  if (!context) return null;
  context.fillStyle = color;
  context.fillRect(0, 0, 1, 1);
  const [red, green, blue, alpha] = context.getImageData(0, 0, 1, 1).data;
  if (alpha === 0) return null;
  return `rgb(${red}, ${green}, ${blue})`;
}

function syncThemeColorMeta() {
  if (typeof document === "undefined" || !document.body) return;
  const metas = document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]');
  if (metas.length === 0) return;

  const probe = document.createElement("span");
  probe.setAttribute("aria-hidden", "true");
  probe.style.cssText =
    "position:fixed;left:-9999px;top:-9999px;width:0;height:0;pointer-events:none;background-color:var(--background)";
  document.body.appendChild(probe);
  const resolved = toRgbString(getComputedStyle(probe).backgroundColor);
  probe.remove();
  if (!resolved) return;

  for (const meta of metas) meta.setAttribute("content", resolved);
}

function applyWithTransitionGuard(apply: () => void) {
  const root = document.documentElement;
  root.classList.add("disable-transitions");
  apply();
  if (releaseTransitionsFrame !== undefined) cancelAnimationFrame(releaseTransitionsFrame);
  releaseTransitionsFrame = requestAnimationFrame(() => {
    root.classList.remove("disable-transitions");
    releaseTransitionsFrame = undefined;
    syncThemeColorMeta();
  });
}

export function resolveThemeMode(mode: ThemeMode): ResolvedThemeMode {
  if (mode === "system") {
    const prefersDark = window.matchMedia?.("(prefers-color-scheme: dark)")?.matches;
    return prefersDark ? "dark" : "light";
  }
  return mode === "dark" ? "dark" : "light";
}

export function applyThemeMode(mode: ThemeMode): ResolvedThemeMode {
  const resolved = resolveThemeMode(mode);
  applyWithTransitionGuard(() => {
    const doc = document.documentElement;
    doc.setAttribute("data-theme-mode", mode);
    doc.classList.toggle("dark", resolved === "dark");
    doc.style.colorScheme = resolved;
  });
  return resolved;
}

export function applyThemePreset(value: string) {
  const preset = normalizeThemePreset(value);
  applyWithTransitionGuard(() => {
    const doc = document.documentElement;
    doc.setAttribute("data-theme-preset", preset);
    const family = themePresetFamily(preset);
    if (family) doc.setAttribute("data-theme-family", family);
    else doc.removeAttribute("data-theme-family");
  });
}

export function subscribeToSystemTheme(onChange: (mode: ResolvedThemeMode) => void): () => void {
  if (typeof window === "undefined") return () => undefined;
  const media = window.matchMedia?.("(prefers-color-scheme: dark)");
  if (!media) return () => undefined;

  const listener = (event: MediaQueryListEvent) => {
    onChange(event.matches ? "dark" : "light");
  };

  media.addEventListener("change", listener);

  return () => {
    media.removeEventListener("change", listener);
  };
}
