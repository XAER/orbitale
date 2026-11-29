let current = "en";
const cache = new Map<string, Intl.NumberFormat>();

/** Set by the i18n provider; every formatter below follows it. */
export function setFormatLocale(code: string) {
  current = code;
}

export function formatLocale(): string {
  return current;
}

const nf = (digits: number) => {
  const key = `${current}:${digits}`;
  let f = cache.get(key);
  if (!f) {
    f = new Intl.NumberFormat(current, { maximumFractionDigits: digits, minimumFractionDigits: digits });
    cache.set(key, f);
  }
  return f;
};

export function decimal(v: number, digits = 2): string {
  return nf(digits).format(v);
}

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
