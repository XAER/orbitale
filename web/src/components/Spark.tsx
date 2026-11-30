import type { Point } from "../api";
import { sparkPath } from "./KpiTile";

/** A small line chart without axes, for tables. */
export function Spark({ points, color, label, width = 96 }: { points: Point[]; color: string; label: string; width?: number }) {
  const p = sparkPath(points, width, 24);
  return (
    <svg viewBox={`0 0 ${width} 28`} width={width} height="28" role="img" aria-label={label} style={{ display: "block" }}>
      {p && <path d={p.line} vectorEffect="non-scaling-stroke" style={{ fill: "none", stroke: color, strokeWidth: 1.5, strokeLinejoin: "round" }} />}
    </svg>
  );
}
