import type { Point } from "../api";

interface Props {
  label: string;
  value: string;
  unit?: string;
  sub?: string;
  color: string;
  points?: Point[];
  loading?: boolean;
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

/** A headline number with a sparkline of its recent history. */
export function KpiTile({ label, value, unit, sub, color, points, loading }: Props) {
  // Without points there is no chart area: the tile stays compact, and a
  // grid row still stretches it to match its neighbours.
  const spark = points ? sparkPath(points, 240, 52) : null;
  return (
    <div className="card" style={{ padding: points ? "18px 18px 0" : 18, display: "flex", flexDirection: "column", gap: 6, overflow: "hidden" }}>
      <span style={{ fontSize: 13, color: "var(--text-secondary)", fontWeight: 500 }}>{label}</span>
      {loading ? (
        <div className="skeleton" style={{ height: 38, width: "60%" }} />
      ) : (
        <div style={{ display: "flex", alignItems: "baseline", gap: 6 }}>
          <span className="num kpi-value">
            {value}
          </span>
          {unit && (
            <span className="num" style={{ fontSize: 13, color: "var(--text-muted)" }}>
              {unit}
            </span>
          )}
        </div>
      )}
      <span style={{ fontSize: 12, color: "var(--text-muted)", minHeight: 16 }}>{sub}</span>
      {points && (
        <svg viewBox="0 0 240 56" preserveAspectRatio="none" aria-hidden="true" style={{ width: "calc(100% + 36px)", margin: "6px -18px 0", height: 56, display: "block" }}>
          {spark && (
            <>
              <path d={spark.area} style={{ fill: color, opacity: 0.16 }} />
              <path d={spark.line} vectorEffect="non-scaling-stroke" style={{ fill: "none", stroke: color, strokeWidth: 2, strokeLinejoin: "round" }} />
            </>
          )}
        </svg>
      )}
    </div>
  );
}
