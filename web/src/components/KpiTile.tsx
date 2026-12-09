import type { ReactNode } from "react";
import type { Point } from "../api";

interface Props {
  label: string;
  value: string;
  unit?: string;
  sub?: string;
  points?: Point[];
  loading?: boolean;
  /** Colours the value when it is a problem, e.g. services down. */
  tone?: "warning" | "critical";
}

export function sparkPath(points: Point[], w: number, h: number): { line: string; area: string } | null {
  if (points.length < 2) return null;
  const t0 = points[0]!.t;
  const t1 = points.at(-1)!.t;
  let lo = Infinity;
  let hi = -Infinity;
  for (const p of points) {
    lo = Math.min(lo, p.v);
    hi = Math.max(hi, p.v);
  }
  const pad = (hi - lo) * 0.15 || 1;
  lo -= pad;
  hi += pad;
  const x = (t: number) => ((t - t0) / (t1 - t0 || 1)) * w;
  const y = (v: number) => h - ((v - lo) / (hi - lo)) * (h - 4);
  const line = points.map((p, i) => `${i ? "L" : "M"}${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`).join("");
  return { line, area: `${line}L${w} ${h}L0 ${h}Z` };
}

/**
 * A row of readings on one hairline strip: label, value, a short note and,
 * where the trend matters, a thin line of its recent history. Readings wrap
 * and grow to fill each row, so the strip never shows holes.
 */
export function KpiStrip({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section aria-label={label} className="kpi-strip">
      <div className="kpi-row">{children}</div>
    </section>
  );
}

export function Kpi({ label, value, unit, sub, points, loading, tone }: Props) {
  const spark = points ? sparkPath(points, 240, 22) : null;
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      {loading ? (
        <div className="skeleton" style={{ height: 30, width: "60%" }} />
      ) : (
        <span className="kpi-value num" data-tone={tone}>
          {value}
          {unit && <span className="kpi-unit">{unit}</span>}
        </span>
      )}
      {sub && <span className="kpi-sub">{sub}</span>}
      {spark && (
        <svg className="kpi-spark" viewBox="0 0 240 24" preserveAspectRatio="none" aria-hidden="true">
          <path d={spark.line} vectorEffect="non-scaling-stroke" />
        </svg>
      )}
    </div>
  );
}
