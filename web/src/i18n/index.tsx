import { createContext, useCallback, useContext, useEffect, useMemo, type ReactNode } from "react";
import en from "./locales/en";
import it from "./locales/it";
import type { MessageKey, Messages, Plural } from "./types";
import { setFormatLocale } from "../format";

export type { MessageKey } from "./types";

/**
 * Available languages. To add one, copy locales/en.ts, translate it, type it
 * as Messages and list it here; see CONTRIBUTING.md.
 */
export const LOCALES: { code: string; name: string; messages: Messages }[] = [
  { code: "en", name: "English", messages: en },
  { code: "it", name: "Italiano", messages: it },
];

export type LocalePref = "auto" | string;

/** Picks the first browser language Orbitale has, else English. */
export function browserLocale(): string {
  const wanted = typeof navigator === "undefined" ? [] : navigator.languages?.length ? navigator.languages : [navigator.language];
  for (const tag of wanted) {
    const base = tag?.toLowerCase().split("-")[0];
    if (base && LOCALES.some((l) => l.code === base)) return base;
  }
  return "en";
}

export function resolveLocale(pref: LocalePref): string {
  return pref !== "auto" && LOCALES.some((l) => l.code === pref) ? pref : browserLocale();
}

type Params = Record<string, string | number>;
export type Translate = (key: MessageKey, params?: Params) => string;

function lookup(messages: Messages, key: string): string | Plural | undefined {
  let node: unknown = messages;
  for (const part of key.split(".")) {
    if (node == null || typeof node !== "object") return undefined;
    node = (node as Record<string, unknown>)[part];
  }
  return typeof node === "string" || (node != null && typeof node === "object" && "other" in node) ? (node as string | Plural) : undefined;
}

function interpolate(text: string, params?: Params): string {
  return params ? text.replace(/\{(\w+)\}/g, (m, name: string) => (name in params ? String(params[name]) : m)) : text;
}

export function createTranslator(code: string): Translate {
  const messages = LOCALES.find((l) => l.code === code)?.messages ?? en;
  const plural = new Intl.PluralRules(code);
  return (key, params) => {
    const entry = lookup(messages, key) ?? lookup(en, key);
    if (entry === undefined) return key;
    if (typeof entry === "string") return interpolate(entry, params);
    const count = Number(params?.count ?? 0);
    const form = entry[plural.select(count) as keyof Plural] ?? entry.other;
    return interpolate(form, params);
  };
}

interface I18n {
  locale: string;
  t: Translate;
}

const Ctx = createContext<I18n>({ locale: "en", t: createTranslator("en") });

let current: Translate = createTranslator("en");

/** The active translator, for helpers called outside components (error text). */
export function translate(key: MessageKey, params?: Params): string {
  return current(key, params);
}

export function I18nProvider({ locale, children }: { locale: string; children: ReactNode }) {
  const value = useMemo(() => {
    // Formatters read the locale at call time; set it before children render.
    setFormatLocale(locale);
    current = createTranslator(locale);
    return { locale, t: current };
  }, [locale]);
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  return useContext(Ctx);
}

/** Shorthand when only the translate function is needed. */
export function useT(): Translate {
  return useContext(Ctx).t;
}

/** Compact duration with translated units: 41d, 5h, 12m, 8s. */
export function useDuration(): (seconds: number) => string {
  const t = useT();
  return useCallback(
    (seconds: number) => {
      const s = Math.max(0, Math.floor(seconds));
      if (s >= 86400) return t("units.d", { n: Math.floor(s / 86400) });
      if (s >= 3600) return t("units.h", { n: Math.floor(s / 3600) });
      if (s >= 60) return t("units.m", { n: Math.floor(s / 60) });
      return t("units.s", { n: s });
    },
    [t],
  );
}
