import { useCallback, useEffect, useState } from "react";
import { api } from "./api";

/** Lab-wide look saved on the server, so every screen shows the same. */
export interface Appearance {
  title?: string;
  accent?: string;
  /** "inter" is the old default, kept so saved looks still load; it now shows the default font. */
  font?: "atkinson" | "inter" | "system" | "mono";
  radius?: "sharp" | "default" | "round";
  density?: "comfortable" | "compact";
}

export const ACCENT_PRESETS = ["#36c2d4", "#9887ef", "#338ced", "#00a888", "#0aac23", "#d28e05", "#e76624", "#e24d8b", "#eb6263"];

type RGB = [number, number, number];

function parseHex(hex: string): RGB | null {
  const m = /^#([0-9a-f]{6})$/i.exec(hex);
  if (!m) return null;
  const n = parseInt(m[1]!, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

const toHex = (c: RGB) => `#${c.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("")}`;

function luminance([r, g, b]: RGB): number {
  const lin = (v: number) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

export function contrast(a: RGB, b: RGB): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number];
  return (hi + 0.05) / (lo + 0.05);
}

const mix = (a: RGB, b: RGB, t: number): RGB => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];

/**
 * Moves the colour towards white or black until it reads as text on bg
 * (WCAG 4.5:1), so any accent a user picks stays legible in both themes.
 */
function legibleOn(c: RGB, bg: RGB, towards: RGB): RGB {
  let out = c;
  for (let t = 0; t <= 1 && contrast(out, bg) < 4.5; t += 0.05) out = mix(c, towards, t);
  return out;
}

const DARK_BG: RGB = [0x12, 0x15, 0x1c];
const LIGHT_BG: RGB = [0xff, 0xff, 0xff];
const BLACK: RGB = [0x0b, 0x0d, 0x12];
const WHITE: RGB = [0xff, 0xff, 0xff];
const ink = (c: RGB) => (contrast(c, BLACK) >= contrast(c, WHITE) ? "#0b0d12" : "#ffffff");

const FONTS: Record<string, string> = {
  system: 'system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
  mono: "var(--font-num)",
};

/** Writes the appearance onto <html> as data attributes and custom properties. */
export function applyAppearance(a: Appearance) {
  const root = document.documentElement;
  const rgb = a.accent ? parseHex(a.accent) : null;
  if (rgb) {
    const dark = legibleOn(rgb, DARK_BG, WHITE);
    const light = legibleOn(rgb, LIGHT_BG, BLACK);
    root.dataset.accent = "custom";
    root.style.setProperty("--user-accent", toHex(dark));
    root.style.setProperty("--user-accent-ink", ink(dark));
    root.style.setProperty("--user-accent-light", toHex(light));
    root.style.setProperty("--user-accent-light-ink", ink(light));
  } else {
    delete root.dataset.accent;
  }
  if (a.font && FONTS[a.font]) root.style.setProperty("--font-ui", FONTS[a.font]!);
  else root.style.removeProperty("--font-ui");
  if (a.radius && a.radius !== "default") root.dataset.radius = a.radius;
  else delete root.dataset.radius;
  if (a.density === "compact") root.dataset.density = "compact";
  else delete root.dataset.density;
}

/** Loads the shared appearance and follows live changes from other screens. */
export function useAppearance(): [Appearance, (a: Appearance) => void] {
  const [appearance, setAppearance] = useState<Appearance>({});
  useEffect(() => {
    api<Appearance>("GET", "/api/v1/appearance")
      .then(setAppearance)
      .catch(() => undefined);
    const on = (e: Event) => setAppearance((e as CustomEvent<Appearance>).detail);
    window.addEventListener("orbitale:appearance", on);
    return () => window.removeEventListener("orbitale:appearance", on);
  }, []);
  useEffect(() => applyAppearance(appearance), [appearance]);
  const set = useCallback((a: Appearance) => setAppearance(a), []);
  return [appearance, set];
}
