import { useCallback, useEffect, useState } from "react";
import { RANGES, type RangeKey } from "./api";
import type { LocalePref } from "./i18n";

export type ThemePref = "system" | "dark" | "light";

export interface Settings {
  theme: ThemePref;
  locale: LocalePref;
  range: RangeKey;
}

const KEY = "orbitale.settings";
const DEFAULTS: Settings = { theme: "system", locale: "auto", range: "6h" };

function load(): Settings {
  try {
    const raw = JSON.parse(localStorage.getItem(KEY) ?? "{}") as Partial<Settings>;
    // Values saved by v0.1 before settings were grouped.
    const legacyTheme = localStorage.getItem("orbitale.theme");
    const legacyRange = localStorage.getItem("orbitale.range");
    const theme = raw.theme ?? legacyTheme;
    const range = raw.range ?? legacyRange;
    return {
      theme: theme === "dark" || theme === "light" || theme === "system" ? theme : DEFAULTS.theme,
      locale: typeof raw.locale === "string" ? raw.locale : DEFAULTS.locale,
      range: range && RANGES.includes(range as RangeKey) ? (range as RangeKey) : DEFAULTS.range,
    };
  } catch {
    return DEFAULTS;
  }
}

function useSystemDark(): boolean {
  const query = "(prefers-color-scheme: dark)";
  const [dark, setDark] = useState(() => window.matchMedia?.(query).matches ?? true);
  useEffect(() => {
    const mq = window.matchMedia?.(query);
    if (!mq) return;
    const on = (e: MediaQueryListEvent) => setDark(e.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return dark;
}

/** Per-browser preferences, persisted in localStorage when it is available. */
export function useSettings(): [Settings, (patch: Partial<Settings>) => void, "dark" | "light"] {
  const [settings, setSettings] = useState(load);
  const systemDark = useSystemDark();
  const theme = settings.theme === "system" ? (systemDark ? "dark" : "light") : settings.theme;

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  useEffect(() => {
    try {
      localStorage.setItem(KEY, JSON.stringify(settings));
    } catch {
      /* storage may be unavailable */
    }
  }, [settings]);

  const update = useCallback((patch: Partial<Settings>) => setSettings((s) => ({ ...s, ...patch })), []);
  return [settings, update, theme];
}
