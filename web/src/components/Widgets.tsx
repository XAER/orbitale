import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type FormEvent, type ReactNode } from "react";
import { api, ApiError, combineSeries, useSeries, type HostSnapshot, type Point, type SeriesResponse, type Value, type ValueSet } from "../api";
import { useAuth } from "../auth";
import { bitrateText, decimal, percent } from "../format";
import { useI18n, useT, type MessageKey } from "../i18n";
import type { Lab } from "../lab";
import { errorText, FormError, LoginForm, SetupForm } from "./Auth";
import type { SetupProps } from "./QuickLinks";
import { ArrowLeftIcon, ArrowRightIcon, ExternalIcon, GripIcon, PencilIcon, TrashIcon, XIcon } from "./Icons";
import { Spark } from "./Spark";

/** Stable ref callback: focuses an element once, when it mounts. */
const focusOnMount = (el: HTMLElement | null) => el?.focus();

// ---------- Types ----------

export type WidgetType = "weather" | "clock" | "note" | "search" | "metric" | "embed" | "values";
export type WidgetSize = "s" | "m" | "l";

interface WeatherConfig {
  place: string;
  lat: number;
  lon: number;
  units?: "metric" | "imperial";
}
interface ClockConfig {
  timezone?: string;
  seconds?: boolean;
  greeting?: boolean;
  name?: string;
}
interface NoteConfig {
  title?: string;
  text: string;
}
interface SearchConfig {
  engine: string;
  url?: string;
}
interface MetricConfig {
  metric: MetricName;
  host?: string;
  label?: string;
}
interface EmbedConfig {
  title?: string;
  url: string;
  height?: number;
}

type ValueFormat = "" | "relative" | "datetime" | "text";
interface ValueItem {
  instance: string;
  key: string;
  label?: string;
  format?: ValueFormat;
}
interface ValuesConfig {
  title?: string;
  items: ValueItem[];
}

type MetricName = "cpu" | "mem" | "net" | "temp" | "disk";

interface ConfigByType {
  weather: WeatherConfig;
  clock: ClockConfig;
  note: NoteConfig;
  search: SearchConfig;
  metric: MetricConfig;
  embed: EmbedConfig;
  values: ValuesConfig;
}

export type Widget = { [K in WidgetType]: { id: string; type: K; size: WidgetSize; config: ConfigByType[K] } }[WidgetType];
type Draft = { id?: string; type: WidgetType; size: WidgetSize; config: Record<string, unknown> };

const TYPES: WidgetType[] = ["weather", "clock", "note", "search", "metric", "values", "embed"];
const SIZES: WidgetSize[] = ["s", "m", "l"];

const DEFAULTS: { [K in WidgetType]: { size: WidgetSize; config: Record<string, unknown> } } = {
  weather: { size: "m", config: { place: "", lat: 0, lon: 0, units: "metric" } },
  clock: { size: "s", config: { greeting: true } },
  note: { size: "s", config: { title: "", text: "" } },
  search: { size: "m", config: { engine: "duckduckgo" } },
  metric: { size: "s", config: { metric: "cpu", host: "" } },
  embed: { size: "l", config: { url: "", title: "", height: 320 } },
  values: { size: "m", config: { title: "", items: [] } },
};

const ENGINES: Record<string, { name: string; url: string }> = {
  duckduckgo: { name: "DuckDuckGo", url: "https://duckduckgo.com/?q=%s" },
  google: { name: "Google", url: "https://www.google.com/search?q=%s" },
  bing: { name: "Bing", url: "https://www.bing.com/search?q=%s" },
  startpage: { name: "Startpage", url: "https://www.startpage.com/do/search?q=%s" },
  brave: { name: "Brave Search", url: "https://search.brave.com/search?q=%s" },
  kagi: { name: "Kagi", url: "https://kagi.com/search?q=%s" },
};

/** Loads the widgets and follows changes made on other screens. */
function useWidgets(): [Widget[] | null, string | null, (w: Widget[]) => void] {
  const [widgets, setWidgets] = useState<Widget[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setWidgets((await api<{ widgets: Widget[] }>("GET", "/api/v1/widgets")).widgets);
      setError(null);
    } catch (err) {
      setError(errorText(err));
    }
  }, []);
  useEffect(() => {
    void load();
    const on = (e: Event) => setWidgets((e as CustomEvent<{ widgets: Widget[] }>).detail.widgets);
    window.addEventListener("orbitale:widgets", on);
    return () => window.removeEventListener("orbitale:widgets", on);
  }, [load]);
  return [widgets, error, setWidgets];
}

/** What a widget is called in lists and labels. */
function widgetName(w: Widget | Draft, t: (k: MessageKey, p?: Record<string, string | number>) => string): string {
  const c = w.config as Record<string, unknown>;
  const base = t(`widgets.types.${w.type}.name` as MessageKey);
  const extra = w.type === "weather" ? c.place : w.type === "note" || w.type === "embed" || w.type === "values" ? c.title : w.type === "metric" ? c.label : undefined;
  return typeof extra === "string" && extra.trim() ? `${base} · ${extra.trim()}` : base;
}

// ---------- Weather ----------

interface WeatherReport {
  place: string;
  units: "metric" | "imperial";
  current: { temp: number; apparent: number; humidity: number; wind: number; code: number; isDay: boolean; time: string };
  today: { max: number; min: number; precipProb: number; code: number; sunrise: string; sunset: string };
  hours: { time: string; temp: number; code: number; precipProb: number }[] | null;
}

type Sky = "clear" | "partly" | "cloud" | "fog" | "rain" | "snow" | "thunder";

/** WMO weather codes as used by Open-Meteo. */
function weatherKind(code: number): { sky: Sky; key: string } {
  if (code === 0) return { sky: "clear", key: "clear" };
  if (code === 1) return { sky: "partly", key: "mainlyClear" };
  if (code === 2) return { sky: "partly", key: "partly" };
  if (code === 3) return { sky: "cloud", key: "overcast" };
  if (code === 45 || code === 48) return { sky: "fog", key: "fog" };
  if (code >= 51 && code <= 55) return { sky: "rain", key: "drizzle" };
  if (code === 56 || code === 57 || code === 66 || code === 67) return { sky: "rain", key: "freezing" };
  if (code >= 61 && code <= 65) return { sky: "rain", key: "rain" };
  if (code >= 71 && code <= 77) return { sky: "snow", key: "snow" };
  if (code >= 80 && code <= 82) return { sky: "rain", key: "showers" };
  if (code === 85 || code === 86) return { sky: "snow", key: "snowShowers" };
  if (code >= 95) return { sky: "thunder", key: "thunder" };
  return { sky: "cloud", key: "overcast" };
}

function SkyIcon({ code, day = true, size = 40 }: { code: number; day?: boolean; size?: number }) {
  const { sky } = weatherKind(code);
  const sun = "var(--status-warning)";
  const cloud = <path d="M7 18h10.5a3.5 3.5 0 0 0 .4-6.98A5 5 0 0 0 8.3 10.2 3.9 3.9 0 0 0 7 18Z" style={{ fill: "var(--surface-1)", stroke: "currentColor" }} />;
  const body =
    sky === "clear" ? (
      day ? (
        <g style={{ stroke: sun }}>
          <circle cx="12" cy="12" r="4.2" style={{ fill: sun }} />
          {[0, 45, 90, 135, 180, 225, 270, 315].map((a) => (
            <path key={a} d="M12 3.2v2" transform={`rotate(${a} 12 12)`} />
          ))}
        </g>
      ) : (
        <path d="M15.5 4.5a7.5 7.5 0 1 0 4 11.5 6 6 0 0 1-4-11.5Z" style={{ fill: "currentColor", opacity: 0.85 }} />
      )
    ) : sky === "partly" ? (
      <>
        {day ? <circle cx="9" cy="8.5" r="3.6" style={{ fill: sun, stroke: sun }} /> : <path d="M10 3.5a5 5 0 1 0 3 8 4 4 0 0 1-3-8Z" style={{ fill: "currentColor", opacity: 0.85 }} />}
        <g transform="translate(2 2)">{cloud}</g>
      </>
    ) : sky === "fog" ? (
      <g>
        <path d="M4 9h16M6 13h12M4 17h16" />
      </g>
    ) : (
      <>
        <g transform="translate(0 -2.5)">{cloud}</g>
        {sky === "rain" && <path d="M9 18.5l-1 2.5M13 18.5l-1 2.5M17 18.5l-1 2.5" style={{ stroke: "var(--accent)" }} />}
        {sky === "snow" && (
          <g style={{ fill: "currentColor", stroke: "none" }}>
            <circle cx="9" cy="20" r="1" />
            <circle cx="13" cy="21" r="1" />
            <circle cx="17" cy="20" r="1" />
          </g>
        )}
        {sky === "thunder" && <path d="M13 15.5l-2.5 4h3l-2 3.5" style={{ stroke: sun }} />}
      </>
    );
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      aria-hidden="true"
      style={{ flex: "none", fill: "none", strokeWidth: 1.6, strokeLinecap: "round", strokeLinejoin: "round", stroke: "currentColor", color: "var(--text-secondary)" }}
    >
      {body}
    </svg>
  );
}

function WeatherWidget({ w }: { w: Extract<Widget, { type: "weather" }> }) {
  const t = useT();
  const [rep, setRep] = useState<WeatherReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const key = `${w.id}|${w.config.lat}|${w.config.lon}|${w.config.units ?? ""}`;
  useEffect(() => {
    let timer = 0;
    let alive = true;
    const load = async () => {
      try {
        const r = await api<WeatherReport>("GET", `/api/v1/widgets/${encodeURIComponent(w.id)}/weather`);
        if (!alive) return;
        setRep(r);
        setError(null);
      } catch (err) {
        if (alive) setError(errorText(err));
      } finally {
        if (alive) timer = window.setTimeout(load, 10 * 60_000);
      }
    };
    void load();
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  if (!rep) {
    return error ? <p className="muted widget-msg">{t("widgets.weather.unavailable", { message: error })}</p> : <div className="skeleton" style={{ height: 72 }} />;
  }
  const deg = (v: number) => `${Math.round(v)}°`;
  const speed = rep.units === "imperial" ? "mph" : "km/h";
  const kind = weatherKind(rep.current.code);
  const desc = t(`widgets.weather.codes.${kind.key}` as MessageKey);
  // Open-Meteo answers in the place's local time ("2026-11-30T16:39").
  const clock = (iso: string) => iso.slice(11, 16);
  const hours = (rep.hours ?? []).slice(0, w.size === "l" ? 12 : 6);
  return (
    <div className="weather" data-size={w.size}>
      <div className="weather-now">
        <SkyIcon code={rep.current.code} day={rep.current.isDay} size={w.size === "s" ? 36 : 48} />
        <div style={{ minWidth: 0 }}>
          <div className="weather-temp num">{deg(rep.current.temp)}</div>
          <div className="weather-place" title={rep.place}>
            {rep.place}
          </div>
        </div>
        {w.size !== "s" && (
          <div className="weather-today">
            <strong>{desc}</strong>
            <span className="num">
              {t("widgets.weather.high")} {deg(rep.today.max)} · {t("widgets.weather.low")} {deg(rep.today.min)}
            </span>
            <span className="num">
              {t("widgets.weather.feels", { temp: deg(rep.current.apparent) })} · {t("widgets.weather.rain")} {Math.round(rep.today.precipProb)}%
            </span>
          </div>
        )}
      </div>
      {w.size === "s" && (
        <p className="weather-s num">
          {desc} · {deg(rep.today.max)} / {deg(rep.today.min)}
        </p>
      )}
      {w.size === "l" && (
        <dl className="weather-facts">
          <div>
            <dt>{t("widgets.weather.humidity")}</dt>
            <dd className="num">{Math.round(rep.current.humidity)}%</dd>
          </div>
          <div>
            <dt>{t("widgets.weather.wind")}</dt>
            <dd className="num">
              {decimal(rep.current.wind, 0)} {speed}
            </dd>
          </div>
          <div>
            <dt>{t("widgets.weather.sunrise")}</dt>
            <dd className="num">{clock(rep.today.sunrise) || "–"}</dd>
          </div>
          <div>
            <dt>{t("widgets.weather.sunset")}</dt>
            <dd className="num">{clock(rep.today.sunset) || "–"}</dd>
          </div>
        </dl>
      )}
      {w.size !== "s" && hours.length > 0 && (
        <ol className="weather-hours" aria-label={t("widgets.weather.next")}>
          {hours.map((h) => (
            <li key={h.time}>
              <span className="num muted">{clock(h.time)}</span>
              <SkyIcon code={h.code} size={22} day={Number(h.time.slice(11, 13)) >= 7 && Number(h.time.slice(11, 13)) < 18} />
              <span className="num">{deg(h.temp)}</span>
              <span className="visually-hidden">{t(`widgets.weather.codes.${weatherKind(h.code).key}` as MessageKey)}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

// ---------- Clock ----------

function useNow(stepMs: number): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    let timer = 0;
    const tick = () => {
      setNow(new Date());
      timer = window.setTimeout(tick, stepMs - (Date.now() % stepMs));
    };
    timer = window.setTimeout(tick, stepMs - (Date.now() % stepMs));
    return () => window.clearTimeout(timer);
  }, [stepMs]);
  return now;
}

function ClockWidget({ w }: { w: Extract<Widget, { type: "clock" }> }) {
  const t = useT();
  const { locale } = useI18n();
  const c = w.config;
  const now = useNow(c.seconds ? 1000 : 10_000);
  const tz = c.timezone || undefined;
  const time = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", second: c.seconds ? "2-digit" : undefined, timeZone: tz }).format(now);
  const date = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", timeZone: tz }).format(now);
  const hour = Number(new Intl.DateTimeFormat("en-GB", { hour: "2-digit", hourCycle: "h23", timeZone: tz }).format(now));
  const greeting = t(hour < 5 ? "widgets.clock.night" : hour < 13 ? "widgets.clock.morning" : hour < 18 ? "widgets.clock.afternoon" : hour < 23 ? "widgets.clock.evening" : "widgets.clock.night");
  return (
    <div className="clock" data-size={w.size}>
      {c.greeting && <p className="clock-greeting">{c.name ? t("widgets.clock.greetName", { greeting, name: c.name }) : greeting}</p>}
      <time className="clock-time num" dateTime={now.toISOString()}>
        {time}
      </time>
      <p className="clock-date">
        {date}
        {tz && <span className="muted"> · {tz.split("/").pop()?.replace(/_/g, " ")}</span>}
      </p>
    </div>
  );
}

// ---------- Note, search, embed ----------

function NoteWidget({ w }: { w: Extract<Widget, { type: "note" }> }) {
  return (
    <div className="note" data-size={w.size}>
      {w.config.title && <h3 className="widget-title">{w.config.title}</h3>}
      <p className="note-text">{w.config.text}</p>
    </div>
  );
}

function SearchWidget({ w }: { w: Extract<Widget, { type: "search" }> }) {
  const t = useT();
  const [q, setQ] = useState("");
  const engine = w.config.engine === "custom" ? { name: hostOf(w.config.url ?? ""), url: w.config.url ?? "" } : (ENGINES[w.config.engine] ?? ENGINES.duckduckgo!);
  const label = t("widgets.search.label", { engine: engine.name });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const query = q.trim();
    if (!query) return;
    window.location.assign(engine.url.replace("%s", encodeURIComponent(query)));
  };
  return (
    <form role="search" className="search-widget" onSubmit={submit}>
      <label className="search" style={{ flex: 1 }}>
        <span className="visually-hidden">{label}</span>
        <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={label} enterKeyHint="search" />
      </label>
      <button type="submit" className="btn">
        {t("widgets.search.go")}
      </button>
    </form>
  );
}

function hostOf(url: string): string {
  try {
    return new URL(url.replace("%s", "q")).hostname;
  } catch {
    return url;
  }
}

function EmbedWidget({ w }: { w: Extract<Widget, { type: "embed" }> }) {
  const t = useT();
  const name = w.config.title || hostOf(w.config.url);
  return (
    <div className="embed">
      <div className="embed-head">
        <h3 className="widget-title">{name}</h3>
        <a href={w.config.url} target="_blank" rel="noopener noreferrer" className="icon-btn" aria-label={t("widgets.embed.open", { name })} title={t("widgets.embed.open", { name })}>
          <ExternalIcon size={14} />
        </a>
      </div>
      <iframe
        src={w.config.url}
        title={name}
        loading="lazy"
        referrerPolicy="no-referrer"
        sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox"
        style={{ height: w.config.height ?? 320 }}
      />
    </div>
  );
}

// ---------- Metric ----------

const METRIC_SERIES: Record<MetricName, { metric: string; combine: "avg" | "sum" | "max" }> = {
  cpu: { metric: "cpu_usage_percent", combine: "avg" },
  mem: { metric: "mem_used_percent", combine: "avg" },
  net: { metric: "net_rx_bits_per_sec", combine: "sum" },
  temp: { metric: "temp_celsius", combine: "max" },
  disk: { metric: "disk_used_percent", combine: "max" },
};

/** Folds every series (hosts, interfaces, mounts, sensors) into one line. */
function fold(res: SeriesResponse | null, how: "avg" | "sum" | "max"): Point[] {
  return combineSeries(res, how);
}

function metricNow(m: MetricName, hosts: HostSnapshot[]): number | null {
  const on = hosts.filter((h) => h.online);
  if (on.length === 0) return null;
  switch (m) {
    case "cpu": {
      const v = on.filter((h) => !h.noCpu);
      return v.length ? v.reduce((a, h) => a + h.cpuPercent, 0) / v.length : null;
    }
    case "mem": {
      const v = on.filter((h) => !h.noMem);
      return v.length ? v.reduce((a, h) => a + h.memUsedPercent, 0) / v.length : null;
    }
    case "net":
      return on.reduce((a, h) => a + h.netRxBitsPerSec, 0);
    case "temp": {
      const v = on.map((h) => h.tempMaxCelsius).filter((x): x is number => x != null);
      return v.length ? Math.max(...v) : null;
    }
    case "disk": {
      const v = on.flatMap((h) => h.disks.map((d) => d.usedPercent));
      return v.length ? Math.max(...v) : null;
    }
  }
}

function metricText(m: MetricName, v: number): string {
  if (m === "net") return bitrateText(v);
  if (m === "temp") return `${Math.round(v)} °C`;
  return `${percent(v)}%`;
}

function MetricWidget({ w, lab }: { w: Extract<Widget, { type: "metric" }>; lab: Lab }) {
  const t = useT();
  const c = w.config;
  const def = METRIC_SERIES[c.metric] ?? METRIC_SERIES.cpu;
  const res = useSeries(def.metric, "1h", c.host || undefined);
  const points = useMemo(() => fold(res.data, def.combine), [res.data, def.combine]);
  const hosts = (lab.hosts ?? []).filter((h) => !c.host || h.name === c.host);
  const now = metricNow(c.metric, hosts);
  const name = c.label || t(`widgets.metric.names.${c.metric}` as MessageKey);
  const color = (c.host && lab.colors.get(c.host)) || lab.palette[0] || "currentColor";
  return (
    <div className="metric-widget">
      <span className="metric-name">
        {name}
        {c.host && !c.label && <span className="muted"> · {c.host}</span>}
      </span>
      <span className="kpi-value num">{lab.hosts === null ? "…" : now === null ? "–" : metricText(c.metric, now)}</span>
      {c.host && hosts.length === 1 && !hosts[0]!.online && <span className="muted">{t("widgets.metric.offline")}</span>}
      <Spark points={points} color={color} label={t("widgets.metric.lastHour", { name })} width={w.size === "s" ? 160 : 320} />
    </div>
  );
}

// ---------- Values (Home Assistant, JSON) ----------

const MAX_VALUE_ITEMS = 12;

/** Device classes whose on/off reads better as open/closed or detected/clear. */
const STATE_WORDS: Record<string, "open" | "detected" | "online" | "problem"> = {
  door: "open",
  window: "open",
  garage_door: "open",
  opening: "open",
  motion: "detected",
  occupancy: "detected",
  presence: "detected",
  moisture: "detected",
  smoke: "detected",
  gas: "detected",
  connectivity: "online",
  problem: "problem",
};

function valueDigits(v: Value): number {
  const frac = v.value.split(".")[1] ?? "";
  return Math.min(frac.replace(/[^0-9]/g, "").length, 2);
}

const ISO_TIME = /^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?$/;

/** Milliseconds since the epoch when the reading is a date and time. */
function valueTime(v: Value): number | null {
  if (!ISO_TIME.test(v.value.trim())) return null;
  const ms = Date.parse(v.value.trim());
  return Number.isNaN(ms) ? null : ms;
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 86400],
  ["month", 30 * 86400],
  ["week", 7 * 86400],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
];

function relative(ms: number, now: number, locale: string): string {
  const diff = (ms - now) / 1000;
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  for (const [unit, secs] of UNITS) if (Math.abs(diff) >= secs) return rtf.format(Math.round(diff / secs), unit);
  return rtf.format(0, "minute");
}

function dateTime(ms: number, now: number, locale: string): string {
  const d = new Date(ms);
  const sameDay = new Date(now).toDateString() === d.toDateString();
  return sameDay ? d.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" }) : d.toLocaleString(locale, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

interface Shown {
  text: string;
  state?: "on" | "off" | "unavailable";
  /** Full date and time, as a tooltip, when the text is relative. */
  title?: string;
}

/** The reading as text and, for on/off readings, the pill state. */
function valueText(v: Value, t: (k: MessageKey) => string, opts: { format?: ValueFormat; now: number; locale: string }): Shown {
  if (v.state === "unavailable") return { text: t("widgets.values.unavailable"), state: "unavailable" };
  const raw = v.value === "" ? "–" : v.value + (v.unit ? ` ${v.unit}` : "");
  if (opts.format === "text") return { text: raw };
  const ms = valueTime(v);
  if (ms != null) {
    const full = new Date(ms).toLocaleString(opts.locale, { dateStyle: "medium", timeStyle: "short" });
    return opts.format === "datetime" ? { text: dateTime(ms, opts.now, opts.locale), title: full } : { text: relative(ms, opts.now, opts.locale), title: full };
  }
  if (v.number != null) return { text: `${decimal(v.number, valueDigits(v))}${v.unit ? (v.unit === "%" || v.unit === "°" ? "" : " ") + v.unit : ""}` };
  if (v.state === "on" || v.state === "off") {
    const words = v.kind === "json" ? "yes" : v.kind === "lock" ? "lock" : v.kind === "cover" ? "open" : (v.deviceClass && STATE_WORDS[v.deviceClass]) || "on";
    return { text: t(`widgets.values.states.${words}.${v.state}` as MessageKey), state: v.state };
  }
  return { text: raw };
}

function findValue(sets: ValueSet[] | null, item: ValueItem): Value | undefined {
  return sets?.find((s) => s.instance === item.instance)?.values.find((v) => v.key === item.key);
}

function ValuesWidget({ w, lab }: { w: Extract<Widget, { type: "values" }>; lab: Lab }) {
  const t = useT();
  const { locale } = useI18n();
  const now = useNow(30_000).getTime();
  const items = w.config.items ?? [];
  const rows = items.map((it) => {
    const v = findValue(lab.values, it);
    const shown: Shown = v ? valueText(v, t, { format: it.format, now, locale }) : { text: lab.values === null ? "…" : "–" };
    return { it, v, label: it.label || v?.label || it.key, ...shown };
  });
  // One reading, or a small tile with up to three: the first one large,
  // the others as a caption ("3 hours ago" then "Feed number 4").
  if ((rows.length === 1 && w.size !== "l") || (w.size === "s" && rows.length <= 3)) {
    const [r, ...rest] = rows as [(typeof rows)[number], ...typeof rows];
    return (
      <div className="metric-widget values-single">
        <span className="metric-name">{w.config.title || r.label}</span>
        {r.state ? (
          <span className="values-state" data-state={r.state} data-problem={r.v?.deviceClass === "problem" || undefined}>
            <span aria-hidden="true" className="pill-dot" />
            {r.text}
          </span>
        ) : (
          <span className="kpi-value num values-big" data-long={r.text.length > 14 || undefined} title={r.title}>
            {r.text}
          </span>
        )}
        {w.config.title && rows.length === 1 && <span className="muted">{r.label}</span>}
        {rest.map((x) => (
          <span key={`${x.it.instance}/${x.it.key}`} className="values-caption">
            <span className="muted">{x.label}</span>{" "}
            <span className={x.state === "on" ? (x.v?.deviceClass === "problem" ? "values-problem" : "values-on") : undefined} title={x.title}>
              {x.text}
            </span>
          </span>
        ))}
      </div>
    );
  }
  return (
    <div className="values-widget">
      {w.config.title && <h3 className="widget-title">{w.config.title}</h3>}
      <dl className="values-list" data-size={w.size}>
        {rows.map((r) => (
          <div key={`${r.it.instance}/${r.it.key}`} title={r.v ? r.it.key : t("widgets.values.missing")}>
            <dt>{r.label}</dt>
            <dd>
              {r.state ? (
                <span className="values-state" data-state={r.state} data-problem={r.v?.deviceClass === "problem" || undefined}>
                  <span aria-hidden="true" className="pill-dot" />
                  {r.text}
                </span>
              ) : (
                <span className={r.v ? "num" : "muted"} title={r.title}>
                  {r.text}
                </span>
              )}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

function WidgetBody({ w, lab }: { w: Widget; lab: Lab }) {
  switch (w.type) {
    case "weather":
      return <WeatherWidget w={w} />;
    case "clock":
      return <ClockWidget w={w} />;
    case "note":
      return <NoteWidget w={w} />;
    case "search":
      return <SearchWidget w={w} />;
    case "metric":
      return <MetricWidget w={w} lab={lab} />;
    case "embed":
      return <EmbedWidget w={w} />;
    case "values":
      return <ValuesWidget w={w} lab={lab} />;
  }
}

// ---------- Editor ----------

interface Place {
  name: string;
  region?: string;
  country?: string;
  lat: number;
  lon: number;
}

function PlacePicker({ value, onPick, invalid }: { value: WeatherConfig; onPick: (p: { place: string; lat: number; lon: number }) => void; invalid: boolean }) {
  const t = useT();
  const { locale } = useI18n();
  const [q, setQ] = useState(value.place);
  const [places, setPlaces] = useState<Place[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const find = async () => {
    if (q.trim().length < 2) return;
    setBusy(true);
    setError(null);
    try {
      const res = await api<{ places: Place[] }>("GET", `/api/v1/geocode?q=${encodeURIComponent(q.trim())}&lang=${encodeURIComponent(locale.slice(0, 2))}`);
      setPlaces(res.places);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="stack">
      <label htmlFor="w-place">{t("widgets.weather.place")}</label>
      <div style={{ display: "flex", gap: 8 }}>
        <input
          id="w-place"
          className="input"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              void find();
            }
          }}
          placeholder="Roma"
          aria-describedby="w-place-help"
          aria-invalid={invalid || undefined}
          style={{ flex: 1 }}
        />
        <button type="button" className="btn" onClick={() => void find()} disabled={busy || q.trim().length < 2}>
          {busy ? t("widgets.weather.finding") : t("widgets.weather.find")}
        </button>
      </div>
      <small id="w-place-help">{t("widgets.weather.placeHelp")}</small>
      {error && <FormError message={error} />}
      {places && places.length === 0 && (
        <p className="muted" role="status" style={{ margin: 0 }}>
          {t("widgets.weather.noPlaces")}
        </p>
      )}
      {places && places.length > 0 && (
        <fieldset className="stack" style={{ border: 0, padding: 0, margin: 0 }}>
          <legend className="visually-hidden">{t("widgets.weather.place")}</legend>
          {places.map((p) => {
            const checked = value.lat === p.lat && value.lon === p.lon;
            return (
              <label key={`${p.lat},${p.lon}`} className="check">
                <input type="radio" name="w-place-pick" checked={checked} onChange={() => onPick({ place: p.name, lat: p.lat, lon: p.lon })} />
                <span>
                  {p.name}
                  <span className="muted"> · {[p.region, p.country].filter(Boolean).join(", ")}</span>
                </span>
              </label>
            );
          })}
        </fieldset>
      )}
      {!places && value.place && value.lat !== 0 && (
        <p className="muted" style={{ margin: 0, fontSize: 13 }}>
          {t("widgets.weather.chosen", { place: value.place })}
        </p>
      )}
    </div>
  );
}

function TextField({
  id,
  label,
  help,
  value,
  onChange,
  invalid,
  ...rest
}: {
  id: string;
  label: string;
  help?: string;
  value: string;
  onChange: (v: string) => void;
  invalid?: boolean;
  maxLength?: number;
  placeholder?: string;
  inputMode?: "url" | "text";
  required?: boolean;
}) {
  return (
    <div className="stack">
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        className="input"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-describedby={help ? `${id}-help` : undefined}
        aria-invalid={invalid || undefined}
        spellCheck={false}
        {...rest}
      />
      {help && <small id={`${id}-help`}>{help}</small>}
    </div>
  );
}

function Check({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="check">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>{label}</span>
    </label>
  );
}

function ValuesPicker({ items, onChange, sets, invalid }: { items: ValueItem[]; onChange: (items: ValueItem[]) => void; sets: ValueSet[]; invalid: boolean }) {
  const t = useT();
  const { locale } = useI18n();
  const [source, setSource] = useState(() => items[0]?.instance ?? sets[0]?.instance ?? "");
  const [query, setQuery] = useState("");
  const set = sets.find((s) => s.instance === source);
  const q = query.trim().toLowerCase();
  const shown = (set?.values ?? []).filter((v) => !q || v.label.toLowerCase().includes(q) || v.key.toLowerCase().includes(q));
  const has = (inst: string, key: string) => items.some((i) => i.instance === inst && i.key === key);
  // Chosen values the integration no longer reports, e.g. after a repository
  // or entity was renamed in its settings.
  const missing = items.filter((it) => !findValue(sets, it));
  const missingHere = missing.filter((it) => it.instance === source && (!q || it.key.toLowerCase().includes(q) || (it.label ?? "").toLowerCase().includes(q)));
  const toggle = (key: string) =>
    onChange(has(source, key) ? items.filter((i) => !(i.instance === source && i.key === key)) : items.length < MAX_VALUE_ITEMS ? [...items, { instance: source, key }] : items);
  const move = (from: number, to: number) => {
    if (to < 0 || to >= items.length) return;
    const next = [...items];
    const [x] = next.splice(from, 1);
    next.splice(to, 0, x!);
    onChange(next);
  };

  if (sets.length === 0) {
    return (
      <p className="notice" role="status" style={{ margin: 0 }}>
        <span>
          {t("widgets.values.noSources")} <a href="/integrations">{t("widgets.values.addSource")}</a>
        </span>
      </p>
    );
  }
  return (
    <>
      <fieldset className="stack values-picked" aria-invalid={invalid || undefined}>
        <legend style={{ fontWeight: 500 }}>{t("widgets.values.chosen", { count: items.length, max: MAX_VALUE_ITEMS })}</legend>
        {items.length === 0 ? (
          <small className={invalid ? "field-error" : undefined}>{t("widgets.values.chooseHint")}</small>
        ) : (
          <>
            {missing.length > 0 && (
              <p className="notice" role="status" data-tone="warning" style={{ margin: 0, flexWrap: "wrap", alignItems: "center" }}>
                <span style={{ flex: "1 1 240px" }}>{t("widgets.values.missingNotice", { count: missing.length })}</span>
                <button type="button" className="btn" onClick={() => onChange(items.filter((it) => findValue(sets, it)))}>
                  {t("widgets.values.removeMissing", { count: missing.length })}
                </button>
              </p>
            )}
            <ol className="values-chosen">
              {items.map((it, i) => {
                const v = findValue(sets, it);
                const name = it.label || v?.label || it.key;
                const source = sets.find((s) => s.instance === it.instance)?.name;
                return (
                  <li key={`${it.instance}/${it.key}`} data-missing={!v || undefined}>
                    <div className="values-row">
                      <input
                        className="input"
                        value={it.label ?? ""}
                        placeholder={v?.label || it.key}
                        maxLength={40}
                        onChange={(e) => onChange(items.map((x, j) => (j === i ? { ...x, label: e.target.value } : x)))}
                        aria-label={t("widgets.values.labelFor", { name })}
                      />
                      {((v && valueTime(v) != null) || it.format) && (
                        <select
                          className="input values-format"
                          value={it.format ?? ""}
                          onChange={(e) => onChange(items.map((x, j) => (j === i ? { ...x, format: e.target.value as ValueFormat } : x)))}
                          aria-label={t("widgets.values.formatFor", { name })}
                          title={t("widgets.values.formatFor", { name })}
                        >
                          <option value="">{t("widgets.values.formats.relative")}</option>
                          <option value="datetime">{t("widgets.values.formats.datetime")}</option>
                          <option value="text">{t("widgets.values.formats.text")}</option>
                        </select>
                      )}
                      <span className="values-row-actions">
                        <button
                          type="button"
                          className="icon-btn"
                          disabled={i === 0}
                          onClick={() => move(i, i - 1)}
                          aria-label={t("widgets.moveBefore", { name })}
                          title={t("widgets.moveBefore", { name })}
                        >
                          <span style={{ display: "inline-flex", transform: "rotate(90deg)" }}>
                            <ArrowLeftIcon size={16} />
                          </span>
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          disabled={i === items.length - 1}
                          onClick={() => move(i, i + 1)}
                          aria-label={t("widgets.moveAfter", { name })}
                          title={t("widgets.moveAfter", { name })}
                        >
                          <span style={{ display: "inline-flex", transform: "rotate(90deg)" }}>
                            <ArrowRightIcon size={16} />
                          </span>
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          onClick={() => onChange(items.filter((_, j) => j !== i))}
                          aria-label={t("widgets.values.remove", { name })}
                          title={t("widgets.values.remove", { name })}
                        >
                          <XIcon size={16} />
                        </button>
                      </span>
                    </div>
                    <div className="values-meta">
                      {!v && (
                        <span className="pill" data-state="warning">
                          {t("widgets.values.missing")}
                        </span>
                      )}
                      <span className="muted" title={it.key}>
                        {[source ?? t("widgets.values.sourceGone"), it.key].join(" · ")}
                      </span>
                    </div>
                  </li>
                );
              })}
            </ol>
          </>
        )}
      </fieldset>
      <div className="stack">
        <span id="w-vsrc" style={{ fontWeight: 500 }}>
          {t("widgets.values.add")}
        </span>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
          <select className="input" aria-labelledby="w-vsrc" value={source} onChange={(e) => setSource(e.target.value)} style={{ flex: "1 1 160px" }}>
            {sets.map((s) => (
              <option key={s.instance} value={s.instance}>
                {s.name}
              </option>
            ))}
          </select>
          <input
            className="input"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("widgets.values.search")}
            aria-label={t("widgets.values.search")}
            style={{ flex: "2 1 200px" }}
          />
        </div>
        <ul className="values-options" aria-labelledby="w-vsrc">
          {shown.length === 0 && missingHere.length === 0 && <li className="muted">{t("widgets.values.noMatch")}</li>}
          {missingHere.map((it) => (
            <li key={`missing/${it.key}`} data-missing>
              <label className="check">
                <input type="checkbox" checked onChange={() => onChange(items.filter((x) => !(x.instance === it.instance && x.key === it.key)))} />
                <span className="values-opt">
                  <span>{it.label || it.key}</span>
                  <span className="muted">{it.key}</span>
                </span>
                <span className="pill" data-state="warning">
                  {t("widgets.values.missing")}
                </span>
              </label>
            </li>
          ))}
          {shown.map((v) => {
            const checked = has(source, v.key);
            return (
              <li key={v.key}>
                <label className="check">
                  <input type="checkbox" checked={checked} disabled={!checked && items.length >= MAX_VALUE_ITEMS} onChange={() => toggle(v.key)} />
                  <span className="values-opt">
                    <span>{v.label}</span>
                    <span className="muted">{v.key}</span>
                  </span>
                  <span className="num muted values-now">{valueText(v, t, { now: Date.now(), locale }).text}</span>
                </label>
              </li>
            );
          })}
        </ul>
      </div>
    </>
  );
}

function ConfigFields({ draft, set, field, hosts, sets }: { draft: Draft; set: (patch: Record<string, unknown>) => void; field?: string; hosts: string[]; sets: ValueSet[] }) {
  const t = useT();
  const c = draft.config;
  const str = (k: string) => (typeof c[k] === "string" ? (c[k] as string) : "");
  switch (draft.type) {
    case "weather":
      return (
        <>
          <PlacePicker value={c as unknown as WeatherConfig} onPick={(p) => set(p)} invalid={field === "place"} />
          <div className="stack">
            <span id="w-units" style={{ fontWeight: 500 }}>
              {t("widgets.weather.units")}
            </span>
            <SegmentedRadio
              labelledBy="w-units"
              value={str("units") || "metric"}
              options={[
                { value: "metric", label: t("widgets.weather.metric") },
                { value: "imperial", label: t("widgets.weather.imperial") },
              ]}
              onChange={(v) => set({ units: v })}
            />
          </div>
        </>
      );
    case "clock": {
      const zones = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : [];
      return (
        <>
          <div className="stack">
            <label htmlFor="w-tz">{t("widgets.clock.timezone")}</label>
            <input
              id="w-tz"
              className="input"
              list="w-tz-list"
              value={str("timezone")}
              onChange={(e) => set({ timezone: e.target.value })}
              placeholder="Europe/Rome"
              aria-describedby="w-tz-help"
              aria-invalid={field === "timezone" || undefined}
              spellCheck={false}
            />
            <datalist id="w-tz-list">
              {zones.map((z) => (
                <option key={z} value={z} />
              ))}
            </datalist>
            <small id="w-tz-help">{t("widgets.clock.timezoneHelp")}</small>
          </div>
          <Check label={t("widgets.clock.seconds")} checked={c.seconds === true} onChange={(v) => set({ seconds: v })} />
          <Check label={t("widgets.clock.greeting")} checked={c.greeting === true} onChange={(v) => set({ greeting: v })} />
          {c.greeting === true && <TextField id="w-name" label={t("widgets.clock.name")} value={str("name")} onChange={(v) => set({ name: v })} maxLength={30} invalid={field === "name"} />}
        </>
      );
    }
    case "note":
      return (
        <>
          <TextField id="w-title" label={t("widgets.note.title")} value={str("title")} onChange={(v) => set({ title: v })} maxLength={60} invalid={field === "title"} />
          <div className="stack">
            <label htmlFor="w-text">{t("widgets.note.text")}</label>
            <textarea
              id="w-text"
              className="input"
              rows={5}
              value={str("text")}
              onChange={(e) => set({ text: e.target.value })}
              maxLength={2000}
              required
              aria-describedby="w-text-help"
              aria-invalid={field === "text" || undefined}
            />
            <small id="w-text-help">{t("widgets.note.textHelp")}</small>
          </div>
        </>
      );
    case "search":
      return (
        <>
          <div className="stack">
            <label htmlFor="w-engine">{t("widgets.search.engine")}</label>
            <select id="w-engine" className="input" value={str("engine") || "duckduckgo"} onChange={(e) => set({ engine: e.target.value })}>
              {Object.entries(ENGINES).map(([k, e]) => (
                <option key={k} value={k}>
                  {e.name}
                </option>
              ))}
              <option value="custom">{t("widgets.search.custom")}</option>
            </select>
          </div>
          {str("engine") === "custom" && (
            <TextField
              id="w-surl"
              label={t("widgets.search.url")}
              help={t("widgets.search.urlHelp")}
              value={str("url")}
              onChange={(v) => set({ url: v })}
              placeholder="https://search.homelab.local/?q=%s"
              inputMode="url"
              invalid={field === "url"}
              required
            />
          )}
        </>
      );
    case "metric":
      return (
        <>
          <div className="stack">
            <label htmlFor="w-metric">{t("widgets.metric.metric")}</label>
            <select id="w-metric" className="input" value={str("metric") || "cpu"} onChange={(e) => set({ metric: e.target.value })}>
              {(Object.keys(METRIC_SERIES) as MetricName[]).map((m) => (
                <option key={m} value={m}>
                  {t(`widgets.metric.names.${m}` as MessageKey)}
                </option>
              ))}
            </select>
          </div>
          <div className="stack">
            <label htmlFor="w-host">{t("widgets.metric.host")}</label>
            <select id="w-host" className="input" value={str("host")} onChange={(e) => set({ host: e.target.value })}>
              <option value="">{t("widgets.metric.allHosts")}</option>
              {[...new Set([...hosts, ...(str("host") ? [str("host")] : [])])].map((h) => (
                <option key={h} value={h}>
                  {h}
                </option>
              ))}
            </select>
          </div>
          <TextField
            id="w-label"
            label={t("widgets.metric.label")}
            help={t("widgets.metric.labelHelp")}
            value={str("label")}
            onChange={(v) => set({ label: v })}
            maxLength={40}
            invalid={field === "label"}
          />
        </>
      );
    case "values":
      return (
        <>
          <TextField
            id="w-vtitle"
            label={t("widgets.values.title")}
            help={t("widgets.values.titleHelp")}
            value={str("title")}
            onChange={(v) => set({ title: v })}
            maxLength={60}
            invalid={field === "title"}
          />
          <ValuesPicker items={Array.isArray(c.items) ? (c.items as ValueItem[]) : []} onChange={(items) => set({ items })} sets={sets} invalid={field === "items"} />
        </>
      );
    case "embed":
      return (
        <>
          <TextField
            id="w-url"
            label={t("widgets.embed.url")}
            help={t("widgets.embed.urlHelp")}
            value={str("url")}
            onChange={(v) => set({ url: v })}
            placeholder="https://grafana.homelab.local/d-solo/…"
            inputMode="url"
            invalid={field === "url"}
            required
          />
          <TextField id="w-etitle" label={t("widgets.embed.title")} value={str("title")} onChange={(v) => set({ title: v })} maxLength={60} invalid={field === "title"} />
          <div className="stack">
            <label htmlFor="w-height">{t("widgets.embed.height")}</label>
            <input
              id="w-height"
              className="input"
              type="number"
              min={120}
              max={1200}
              step={10}
              value={typeof c.height === "number" ? c.height : 320}
              onChange={(e) => set({ height: Number(e.target.value) })}
              aria-invalid={field === "height" || undefined}
              style={{ maxWidth: 140 }}
            />
          </div>
        </>
      );
  }
}

function SegmentedRadio({ labelledBy, value, options, onChange }: { labelledBy: string; value: string; options: { value: string; label: string }[]; onChange: (v: string) => void }) {
  return (
    <div role="radiogroup" aria-labelledby={labelledBy} className="segmented" style={{ alignSelf: "flex-start" }}>
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={value === o.value} aria-pressed={value === o.value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}

function WidgetDialog({ widget, hosts, sets, onSave, onClose }: { widget: Widget | null; hosts: string[]; sets: ValueSet[]; onSave: (d: Draft) => Promise<void>; onClose: () => void }) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const [draft, setDraft] = useState<Draft | null>(widget ? { id: widget.id, type: widget.type, size: widget.size, config: { ...(widget.config as unknown as Record<string, unknown>) } } : null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [field, setField] = useState<string | undefined>();

  useEffect(() => {
    ref.current?.showModal();
  }, []);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!draft) return;
    if (draft.type === "weather" && !(typeof draft.config.place === "string" && draft.config.place && (draft.config.lat !== 0 || draft.config.lon !== 0))) {
      setField("place");
      setError(t("widgets.weather.placeHelp"));
      return;
    }
    if (draft.type === "values" && !(Array.isArray(draft.config.items) && draft.config.items.length > 0)) {
      setField("items");
      setError(t("widgets.values.chooseHint"));
      return;
    }
    setBusy(true);
    setError(null);
    setField(undefined);
    try {
      await onSave(draft);
      ref.current?.close();
    } catch (err) {
      if (err instanceof ApiError) setField(err.field);
      setError(errorText(err));
      setBusy(false);
    }
  };

  const typeName = draft ? t(`widgets.types.${draft.type}.name` as MessageKey) : "";
  return (
    <dialog ref={ref} className="dialog" aria-labelledby="widget-dialog-title" onClose={onClose}>
      {!draft ? (
        <div className="stack-lg">
          <h2 id="widget-dialog-title" className="section-title">
            {t("widgets.chooseType")}
          </h2>
          <ul className="grid-types">
            {TYPES.map((ty) => (
              <li key={ty}>
                <button type="button" className="type-card" onClick={() => setDraft({ type: ty, size: DEFAULTS[ty].size, config: { ...DEFAULTS[ty].config } })}>
                  <strong>{t(`widgets.types.${ty}.name` as MessageKey)}</strong>
                  <span className="muted">{t(`widgets.types.${ty}.description` as MessageKey)}</span>
                </button>
              </li>
            ))}
          </ul>
          <div>
            <button type="button" className="btn" onClick={() => ref.current?.close()}>
              {t("common.cancel")}
            </button>
          </div>
        </div>
      ) : (
        <form className="stack-lg" onSubmit={submit} noValidate={draft.type === "weather"}>
          <h2 id="widget-dialog-title" className="section-title">
            {widget ? t("widgets.editTitle", { name: typeName }) : t("widgets.addTitle", { name: typeName })}
          </h2>
          <ConfigFields draft={draft} set={(patch) => setDraft({ ...draft, config: { ...draft.config, ...patch } })} field={field} hosts={hosts} sets={sets} />
          <div className="stack">
            <span id="w-size" style={{ fontWeight: 500 }}>
              {t("widgets.size")}
            </span>
            <SegmentedRadio
              labelledBy="w-size"
              value={draft.size}
              options={SIZES.map((s) => ({ value: s, label: t(`widgets.sizes.${s}`) }))}
              onChange={(v) => setDraft({ ...draft, size: v as WidgetSize })}
            />
          </div>
          {error && <FormError message={error} />}
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button type="submit" className="btn btn-primary" disabled={busy}>
              {busy ? t("widgets.saving") : t("widgets.save")}
            </button>
            {!widget && (
              <button type="button" className="btn" onClick={() => setDraft(null)} disabled={busy}>
                {t("common.back")}
              </button>
            )}
            <button type="button" className="btn" onClick={() => ref.current?.close()}>
              {t("common.cancel")}
            </button>
          </div>
        </form>
      )}
    </dialog>
  );
}

// ---------- Zone ----------

/** The customisable zone above the quick links, edited in place by the admin. */
export function Widgets({ lab, onEmpty, editRequest }: { lab: Lab } & SetupProps) {
  const t = useT();
  const { status, refresh } = useAuth();
  const [widgets, error, setWidgets] = useWidgets();
  const [editing, setEditing] = useState(false);
  const empty = widgets !== null && widgets.length === 0 && !editing;
  // On Overview the empty state is one shared setup line instead of a card.
  useEffect(() => onEmpty?.(empty), [empty, onEmpty]);
  useEffect(() => {
    if (editRequest) setEditing(true);
  }, [editRequest]);
  const [dialog, setDialog] = useState<{ widget: Widget | null } | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dragId, setDragId] = useState<string | null>(null);
  const [confirmId, setConfirmId] = useState<string | null>(null);
  const canEdit = status?.authenticated === true;
  const hosts = useMemo(() => (lab.hosts ?? []).map((h) => h.name), [lab.hosts]);

  /** Saves the whole list; the server answers with ids for new widgets. */
  const save = async (next: (Widget | Draft)[]) => {
    const res = await api<{ widgets: Widget[] }>("PUT", "/api/v1/widgets", { widgets: next });
    setWidgets(res.widgets);
  };
  const saveQuietly = async (next: Widget[]) => {
    const prev = widgets;
    setWidgets(next);
    try {
      await save(next);
      setNotice(null);
    } catch (err) {
      if (prev) setWidgets(prev);
      setNotice(errorText(err));
    }
  };
  const move = (from: number, to: number) => {
    if (!widgets || to < 0 || to >= widgets.length || from === to) return;
    const next = [...widgets];
    const [item] = next.splice(from, 1);
    next.splice(to, 0, item!);
    void saveQuietly(next);
  };
  const onDrop = (e: DragEvent, target: string) => {
    e.preventDefault();
    if (!widgets || !dragId) return;
    move(
      widgets.findIndex((w) => w.id === dragId),
      widgets.findIndex((w) => w.id === target),
    );
    setDragId(null);
  };

  if (error) return <FormError message={t("common.loadError", { message: error })} />;
  if (!widgets) return null;
  if (empty && onEmpty) return null;
  if (empty) {
    return (
      <section className="card links-empty" aria-labelledby="h-widgets">
        <div>
          <h2 id="h-widgets" className="section-title">
            {t("widgets.title_section")}
          </h2>
          <p className="muted" style={{ margin: "4px 0 0", fontSize: 13 }}>
            {t("widgets.empty")}
          </p>
        </div>
        <button type="button" className="btn" onClick={() => setEditing(true)}>
          + {t("widgets.add")}
        </button>
      </section>
    );
  }

  const header = (
    <div className="widgets-head" data-editing={editing || undefined}>
      <h2 id="h-widgets" className={editing ? "section-title" : "section-title visually-hidden"}>
        {t("widgets.title_section")}
      </h2>
      <button type="button" className={editing ? "btn btn-primary" : "btn btn-quiet widgets-edit"} aria-pressed={editing} onClick={() => setEditing(!editing)} style={{ marginLeft: "auto" }}>
        {editing ? t("widgets.done") : t("widgets.edit")}
        {!editing && <span className="visually-hidden"> {t("widgets.title_section")}</span>}
      </button>
    </div>
  );

  let body: ReactNode;
  if (editing && !canEdit) {
    body = status?.setupRequired ? <SetupForm onDone={() => void refresh()} /> : <LoginForm onDone={() => void refresh()} />;
  } else if (editing) {
    body = (
      <>
        <p className="muted" style={{ margin: 0, fontSize: 13 }}>
          {t("widgets.editHint")}
        </p>
        <ul className="grid-links" data-editing>
          {widgets.map((w, i) => {
            const name = widgetName(w, t);
            return (
              <li
                key={w.id}
                draggable
                onDragStart={(e) => {
                  setDragId(w.id);
                  e.dataTransfer.effectAllowed = "move";
                }}
                onDragEnd={() => setDragId(null)}
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => onDrop(e, w.id)}
                data-dragging={dragId === w.id || undefined}
              >
                <div className="link-tile" data-edit>
                  <GripIcon size={16} />
                  <span className="link-text">
                    <strong>{name}</strong>
                    <span>{t(`widgets.sizes.${w.size}`)}</span>
                  </span>
                  {confirmId === w.id ? (
                    <span className="tile-confirm" role="group" aria-label={t("widgets.confirmDelete", { name })} onKeyDown={(e) => e.key === "Escape" && setConfirmId(null)}>
                      <span>{t("widgets.confirmDelete", { name })}</span>
                      <button type="button" className="btn btn-danger" onClick={() => void saveQuietly(widgets.filter((x) => x.id !== w.id)).then(() => setConfirmId(null))}>
                        {t("widgets.remove")}
                      </button>
                      <button type="button" className="btn" ref={focusOnMount} onClick={() => setConfirmId(null)}>
                        {t("common.cancel")}
                      </button>
                    </span>
                  ) : (
                    <span className="link-actions">
                      <select
                        className="size-select"
                        value={w.size}
                        onChange={(e) => void saveQuietly(widgets.map((x) => (x.id === w.id ? { ...x, size: e.target.value as WidgetSize } : x)) as Widget[])}
                        aria-label={t("widgets.sizeOne", { name })}
                        title={t("widgets.sizeOne", { name })}
                      >
                        {SIZES.map((s) => (
                          <option key={s} value={s}>
                            {t(`widgets.sizes.${s}`)}
                          </option>
                        ))}
                      </select>
                      <button
                        type="button"
                        className="icon-btn"
                        disabled={i === 0}
                        onClick={() => move(i, i - 1)}
                        aria-label={t("widgets.moveBefore", { name })}
                        title={t("widgets.moveBefore", { name })}
                      >
                        <ArrowLeftIcon size={16} />
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        disabled={i === widgets.length - 1}
                        onClick={() => move(i, i + 1)}
                        aria-label={t("widgets.moveAfter", { name })}
                        title={t("widgets.moveAfter", { name })}
                      >
                        <ArrowRightIcon size={16} />
                      </button>
                      <button type="button" className="icon-btn" onClick={() => setDialog({ widget: w })} aria-label={t("widgets.editOne", { name })} title={t("widgets.editOne", { name })}>
                        <PencilIcon size={16} />
                      </button>
                      <button type="button" className="icon-btn" onClick={() => setConfirmId(w.id)} aria-label={t("widgets.deleteOne", { name })} title={t("widgets.deleteOne", { name })}>
                        <TrashIcon size={16} />
                      </button>
                    </span>
                  )}
                </div>
              </li>
            );
          })}
          <li>
            <button type="button" className="link-tile link-add" onClick={() => setDialog({ widget: null })}>
              + {t("widgets.add")}
            </button>
          </li>
        </ul>
      </>
    );
  } else {
    body = (
      <ul className="grid-widgets">
        {widgets.map((w) => (
          <li key={w.id} data-size={w.size} data-type={w.type} className="card widget">
            <WidgetBody w={w} lab={lab} />
          </li>
        ))}
      </ul>
    );
  }

  return (
    <section aria-labelledby="h-widgets" className="stack-lg widgets" style={{ gap: 12 }}>
      {header}
      {notice && <FormError message={notice} />}
      {body}
      {dialog && (
        <WidgetDialog
          widget={dialog.widget}
          hosts={hosts}
          sets={lab.values ?? []}
          onClose={() => setDialog(null)}
          onSave={async (d) => {
            const list: (Widget | Draft)[] = widgets.map((x) => (x.id === d.id ? d : x));
            if (!d.id) list.push(d);
            await save(list);
          }}
        />
      )}
    </section>
  );
}
