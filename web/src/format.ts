import { locale } from "./i18n";

const nf = (digits: number) =>
  new Intl.NumberFormat(locale, { maximumFractionDigits: digits, minimumFractionDigits: digits });

export function percent(v: number): string {
  return nf(0).format(v);
}

/** Bytes with binary units: 39.7 GB style, one decimal under 100. */
export function bytes(v: number): { value: string; unit: string } {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return { value: nf(v < 100 && i > 0 ? 1 : 0).format(v), unit: units[i] ?? "B" };
}

export function bytesText(v: number): string {
  const b = bytes(v);
  return `${b.value} ${b.unit}`;
}

/** Bits per second, decimal units as network gear reports them. */
export function bitrate(v: number): { value: string; unit: string } {
  const units = ["b/s", "Kb/s", "Mb/s", "Gb/s"];
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return { value: nf(v < 10 && i > 0 ? 1 : 0).format(v), unit: units[i] ?? "b/s" };
}

export function bitrateText(v: number): string {
  const b = bitrate(v);
  return `${b.value} ${b.unit}`;
}

/** Compact duration: 41d, 5h, 12m, 8s. */
export function duration(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  if (s >= 86400) return `${Math.floor(s / 86400)}d`;
  if (s >= 3600) return `${Math.floor(s / 3600)}h`;
  if (s >= 60) return `${Math.floor(s / 60)}m`;
  return `${s}s`;
}
