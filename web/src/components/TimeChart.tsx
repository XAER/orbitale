import { useEffect, useMemo, useRef, useState } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";
import type { Point } from "../api";
import { useI18n } from "../i18n";

export interface ChartSeries {
  name: string;
  color: string;
  points: Point[];
}

interface Props {
  series: ChartSeries[];
  /** Formats a value for the axis and the legend. */
  format: (v: number) => string;
  /** Fixed y range, e.g. [0, 100] for percentages. */
  yRange?: [number, number];
  height?: number;
  /** Draws a dot on every point: for sparse series such as speed tests. */
  dots?: boolean;
  label: string;
}

const cssVar = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();

/** Typical spacing of a series' points, in seconds. */
function medianStep(points: Point[]): number {
  if (points.length < 2) return 0;
  const d = points
    .slice(1)
    .map((p, i) => p.t - points[i]!.t)
    .sort((a, b) => a - b);
  return d[Math.floor(d.length / 2)]!;
}

/**
 * Aligns series on a shared, sorted time axis as uPlot expects. Hosts poll
 * at their own times, so on the shared axis a series has holes at the other
 * series' timestamps; those are filled by interpolating between its own
 * neighbours, or every line would break into isolated dots. Holes longer
 * than a few polls stay empty and show as real gaps.
 */
export function align(series: ChartSeries[]): uPlot.AlignedData {
  const ts = [...new Set(series.flatMap((s) => s.points.map((p) => p.t)))].sort((a, b) => a - b);
  const index = new Map(ts.map((t, i) => [t, i]));
  const cols = series.map((s) => {
    const col: (number | null)[] = new Array<number | null>(ts.length).fill(null);
    const pts = [...s.points].sort((a, b) => a.t - b.t);
    for (const p of pts) col[index.get(p.t)!] = p.v;
    const maxGap = Math.max(3 * medianStep(pts), 30);
    for (let k = 1; k < pts.length; k++) {
      const a = pts[k - 1]!,
        b = pts[k]!;
      if (b.t - a.t > maxGap) continue;
      for (let i = index.get(a.t)! + 1; i < index.get(b.t)!; i++) col[i] = a.v + ((b.v - a.v) * (ts[i]! - a.t)) / (b.t - a.t);
    }
    return col;
  });
  return [ts, ...cols] as uPlot.AlignedData;
}

/** Default chart height follows the viewport: 220px on laptops, up to 420px on 27" and taller screens. */
function useAutoHeight(fixed?: number): number {
  const pick = () => Math.round(Math.min(420, Math.max(220, window.innerHeight * 0.28)));
  const [h, setH] = useState(pick);
  useEffect(() => {
    if (fixed) return;
    const on = () => setH(pick());
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, [fixed]);
  return fixed ?? h;
}

/**
 * Line chart for time series, rendered on canvas by uPlot so tens of
 * thousands of points stay cheap on a wall tablet. Hovering shows a
 * crosshair and the values of every series in the legend.
 */
export function TimeChart({ series, format, yRange, height: fixedHeight, label, dots }: Props) {
  const height = useAutoHeight(fixedHeight);
  const host = useRef<HTMLDivElement>(null);
  const plot = useRef<uPlot | null>(null);
  const { locale, t } = useI18n();
  const data = useMemo(() => align(series), [series]);
  const shape = series.map((s) => `${s.name}:${s.color}`).join("|");
  // Index of the point under the cursor, or null for the latest values.
  const [cursor, setCursor] = useState<number | null>(null);
  // Series the user switched off, by name, kept across rebuilds.
  const [hidden, setHidden] = useState<Set<string>>(() => new Set());
  const hiddenRef = useRef(hidden);
  hiddenRef.current = hidden;

  // (Re)create the chart when the set of series changes.
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const axis = cssVar("--text-muted");
    const grid = cssVar("--grid");
    const timeFmt = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });
    const dayFmt = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });
    const opts: uPlot.Options = {
      width: el.clientWidth,
      height,
      padding: [8, 8, 0, 0],
      cursor: { points: { size: 8 }, drag: { x: false, y: false } },
      legend: { show: false },
      hooks: { setCursor: [(u) => setCursor(u.cursor.idx ?? null)] },
      scales: {
        // A single sample (e.g. right after adding a host) would otherwise stretch the axis over years.
        x: { time: true, range: (_u, min, max) => (max - min < 60 ? [min - 300, max + 60] : [min, max]) },
        y: yRange ? { range: yRange } : { range: (_u, _min, max) => [0, max > 0 ? max * 1.1 : 1] },
      },
      axes: [
        {
          stroke: axis,
          grid: { show: false },
          ticks: { show: false },
          font: `11px ${cssVar("--font-num")}`,
          values: (_u, splits) => {
            const span = (splits.at(-1) ?? 0) - (splits[0] ?? 0);
            return splits.map((s) => (span > 2 * 86400 ? dayFmt : timeFmt).format(new Date(s * 1000)));
          },
        },
        {
          stroke: axis,
          grid: { stroke: grid, width: 1 },
          ticks: { show: false },
          size: 56,
          font: `11px ${cssVar("--font-num")}`,
          values: (_u, splits) => splits.map(format),
        },
      ],
      series: [
        { label: t("common.time"), value: (_u, v) => (v == null ? "–" : new Date(v * 1000).toLocaleString(locale)) },
        ...series.map((s) => ({
          label: s.name,
          show: !hiddenRef.current.has(s.name),
          stroke: s.color,
          width: 2,
          points: dots ? { show: true, size: 5, fill: s.color } : { show: false },
          value: (_u: uPlot, v: number | null) => (v == null ? "–" : format(v)),
        })),
      ],
    };
    plot.current = new uPlot(opts, data, el);
    const ro = new ResizeObserver(() => plot.current?.setSize({ width: el.clientWidth, height }));
    ro.observe(el);
    return () => {
      ro.disconnect();
      plot.current?.destroy();
      plot.current = null;
    };
    // data is applied by the effect below; rebuilding on every refresh would lose hover state
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shape, height, yRange?.[0], yRange?.[1], locale, dots]);

  useEffect(() => {
    plot.current?.setData(data);
  }, [data]);

  const toggle = (i: number, name: string) => {
    const next = new Set(hidden);
    if (next.has(name)) next.delete(name);
    else next.add(name);
    setHidden(next);
    plot.current?.setSeries(i + 1, { show: !next.has(name) });
  };

  const ts = data[0];
  const at = cursor != null && cursor < ts.length ? cursor : null;
  const when = at != null ? new Date(ts[at]! * 1000).toLocaleString(locale, { weekday: "short", hour: "2-digit", minute: "2-digit" }) : null;

  return (
    <div className="chart">
      <div ref={host} role="img" aria-label={label} style={{ width: "100%", minHeight: height }} />
      <div className="chart-legend">
        <span className="chart-legend-when" aria-hidden={at == null}>
          {when ?? t("chart.latest")}
        </span>
        {series.map((s, i) => {
          const col = data[i + 1] as (number | null)[];
          let v: number | null = null;
          if (at != null) v = col[at] ?? null;
          else for (let k = col.length - 1; k >= 0 && v == null; k--) v = col[k] ?? null;
          const off = hidden.has(s.name);
          const item = (
            <>
              <span className="chart-swatch" style={{ background: s.color }} aria-hidden />
              <span className="chart-legend-name">{s.name}</span>
              <span className="chart-legend-value">{off || v == null ? "–" : format(v)}</span>
            </>
          );
          return series.length > 1 ? (
            <button key={s.name} type="button" className="chart-legend-item" aria-pressed={!off} title={t(off ? "chart.show" : "chart.hide", { name: s.name })} onClick={() => toggle(i, s.name)}>
              {item}
            </button>
          ) : (
            <span key={s.name} className="chart-legend-item">
              {item}
            </span>
          );
        })}
      </div>
    </div>
  );
}
