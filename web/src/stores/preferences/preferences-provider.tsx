"use client";

import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState } from "react";

import { type StoreApi, useStore } from "zustand";

import { getClientCookie } from "@/lib/cookie.client";
import { type FontKey, fontRegistry } from "@/lib/fonts/registry";
import { getLocalStorageValue } from "@/lib/local-storage.client";
import {
  CONTENT_LAYOUT_VALUES,
  NAVBAR_STYLE_VALUES,
  SIDEBAR_COLLAPSIBLE_VALUES,
  SIDEBAR_VARIANT_VALUES,
} from "@/lib/preferences/layout";
import {
  applyContentLayout,
  applyFont,
  applyNavbarStyle,
  applySidebarCollapsible,
  applySidebarVariant,
} from "@/lib/preferences/layout-utils";
import { PREFERENCE_DEFAULTS, PREFERENCE_PERSISTENCE, type PreferenceKey } from "@/lib/preferences/preferences-config";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import { normalizeThemePreset, THEME_MODE_VALUES, THEME_PRESET_VALUES } from "@/lib/preferences/theme";
import { applyThemeMode, applyThemePreset, subscribeToSystemTheme } from "@/lib/preferences/theme-utils";

import { createPreferencesStore, type PreferencesState } from "./preferences-store";

const PreferencesStoreContext = createContext<StoreApi<PreferencesState> | null>(null);

const FONT_VALUES = Object.keys(fontRegistry) as FontKey[];
const useIsomorphicLayoutEffect = typeof window === "undefined" ? useEffect : useLayoutEffect;

function getSafeValue<T extends string>(raw: string | null, allowed: readonly T[]): T | undefined {
  if (!raw) return undefined;
  return allowed.includes(raw as T) ? (raw as T) : undefined;
}

function readPersisted(key: PreferenceKey): string | null {
  const mode = PREFERENCE_PERSISTENCE[key];
  if (mode === "localStorage") return getLocalStorageValue(key);
  if (mode === "client-cookie" || mode === "server-cookie") return getClientCookie(key) ?? null;
  return null;
}

type SavedPreferences = Pick<
  PreferencesState,
  "themeMode" | "themePreset" | "font" | "contentLayout" | "navbarStyle" | "sidebarVariant" | "sidebarCollapsible"
>;

function readSavedState(): SavedPreferences {
  return {
    themeMode: getSafeValue(readPersisted("theme_mode"), THEME_MODE_VALUES) ?? PREFERENCE_DEFAULTS.theme_mode,
    themePreset:
      getSafeValue(normalizeThemePreset(readPersisted("theme_preset")), THEME_PRESET_VALUES) ??
      PREFERENCE_DEFAULTS.theme_preset,
    font: getSafeValue(readPersisted("font"), FONT_VALUES) ?? PREFERENCE_DEFAULTS.font,
    contentLayout:
      getSafeValue(readPersisted("content_layout"), CONTENT_LAYOUT_VALUES) ?? PREFERENCE_DEFAULTS.content_layout,
    navbarStyle: getSafeValue(readPersisted("navbar_style"), NAVBAR_STYLE_VALUES) ?? PREFERENCE_DEFAULTS.navbar_style,
    sidebarVariant:
      getSafeValue(readPersisted("sidebar_variant"), SIDEBAR_VARIANT_VALUES) ?? PREFERENCE_DEFAULTS.sidebar_variant,
    sidebarCollapsible:
      getSafeValue(readPersisted("sidebar_collapsible"), SIDEBAR_COLLAPSIBLE_VALUES) ??
      PREFERENCE_DEFAULTS.sidebar_collapsible,
  };
}

export const PreferencesStoreProvider = ({
  children,
  themeMode,
  themePreset,
  font,
  contentLayout,
  navbarStyle,
}: {
  children: React.ReactNode;
  themeMode: PreferencesState["themeMode"];
  themePreset: PreferencesState["themePreset"];
  font: PreferencesState["font"];
  contentLayout: PreferencesState["contentLayout"];
  navbarStyle: PreferencesState["navbarStyle"];
}) => {
  const [store] = useState<StoreApi<PreferencesState>>(() =>
    createPreferencesStore({
      themeMode,
      themePreset,
      font,
      contentLayout,
      navbarStyle,
    }),
  );

  const domSnapshotRef = useRef<Partial<PreferencesState> | null>(null);

  useIsomorphicLayoutEffect(() => {
    const rawPreset = readPersisted("theme_preset");
    const saved = readSavedState();
    const resolved = applyThemeMode(saved.themeMode);
    applyThemePreset(saved.themePreset);
    applyContentLayout(saved.contentLayout);
    applyNavbarStyle(saved.navbarStyle);
    applySidebarVariant(saved.sidebarVariant);
    applySidebarCollapsible(saved.sidebarCollapsible);
    applyFont(saved.font);
    if (rawPreset && rawPreset !== saved.themePreset) {
      void persistPreference("theme_preset", saved.themePreset);
    }

    const domState = { ...saved, resolvedThemeMode: resolved, isSynced: true };
    domSnapshotRef.current = domState;
    store.setState((prev) => ({ ...prev, ...domState }));
  }, [store]);

  useEffect(() => {
    let unsubscribeMedia: (() => void) | undefined;

    const applyFromMode = (mode: PreferencesState["themeMode"]) => {
      unsubscribeMedia?.();
      const resolved = applyThemeMode(mode);
      store.setState((prev) => ({ ...prev, resolvedThemeMode: resolved }));

      if (mode === "system") {
        unsubscribeMedia = subscribeToSystemTheme(() => {
          const next = applyThemeMode("system");
          store.setState((prev) => ({ ...prev, resolvedThemeMode: next }));
        });
      }
    };

    const startMode = domSnapshotRef.current?.themeMode ?? store.getState().themeMode;
    applyFromMode(startMode);

    const unsubscribeStore = store.subscribe((s, p) => {
      if (s.themeMode !== p.themeMode) applyFromMode(s.themeMode);
      if (s.themePreset !== p.themePreset) applyThemePreset(s.themePreset);
    });

    return () => {
      unsubscribeMedia?.();
      unsubscribeStore();
    };
  }, [store]);

  return <PreferencesStoreContext.Provider value={store}>{children}</PreferencesStoreContext.Provider>;
};

export const usePreferencesStore = <T,>(selector: (state: PreferencesState) => T): T => {
  const store = useContext(PreferencesStoreContext);
  if (!store) throw new Error("Missing PreferencesStoreProvider");
  return useStore(store, selector);
};
