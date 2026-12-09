import { useId, useMemo } from "react";
import { useSeries, type RangeKey, type SeriesResponse } from "../api";
import { decimal, formatLocale } from "../format";
import { useT } from "../i18n";
import { RES_LABEL } from "./Page";
import { TimeChart, type ChartSeries } from "./TimeChart";
import { loadErrorText } from "./Auth";

/** Lines drawn in the chart; the table lists a few more. */
const CHART_LINES = 5;
const TABLE_ROWS = 10;

export interface ProcRow {
  key: string;
  proc: string;
  container: string;
  /** Average share of the whole CPU over the window, in percent. */
  avg: number;
  peak: number;
  peakAt: number;
  points: { t: number; v: number; min: number; max: number }[];
}

/** Seconds each point stands for: the agent interval for raw data. */
function pointStep(res: SeriesResponse): number {
  if (res.resolution === "1m") return 60;
  if (res.resolution === "1h") return 3600;
  const diffs: number[] = [];
  for (const s of res.series) {
    const pts = s.points ?? [];
    for (let i = 1; i < pts.length; i++) diffs.push(pts[i]!.t - pts[i - 1]!.t);
  }
  if (diffs.length === 0) return 10;
  diffs.sort((a, b) => a - b);
  return Math.max(diffs[Math.floor(diffs.length / 4)]!, 1);
}

/**
 * Ranks process groups by their average share of the CPU over the window.
 * The agent only sends the busiest groups, so a missing point counts as
 * idle rather than being averaged away.
 */
export function rankProcesses(res: SeriesResponse | null): ProcRow[] {
  if (!res) return [];
  const step = pointStep(res);
  const span = Math.max(res.to - res.from, step);
  const rows = res.series.map((s) => {
    const pts = s.points ?? [];
    let sum = 0,
      peak = 0,
      peakAt = 0;
    for (const p of pts) {
      sum += p.v * step;
      const m = Math.max(p.max, p.v);
      if (m > peak) {
        peak = m;
        peakAt = p.t;
      }
    }
    const proc = s.labels?.proc ?? "?";
    const container = s.labels?.container ?? "";
    return { key: `${proc}\u0000${container}`, proc, container, avg: Math.min(sum / span, 100), peak, peakAt, points: pts };
  });
  return rows.filter((r) => r.points.length > 0).sort((a, b) => b.avg - a.avg || b.peak - a.peak);
}

function pct(v: number): string {
  if (v === 0) return "0%";
  if (v < 0.05) return `< ${decimal(0.1, 1)}%`;
  return `${decimal(v, v < 10 ? 1 : 0)}%`;
}

/** The busiest processes of one host over the selected window. */
export function TopProcesses({ host, range, palette, agent }: { host: string; range: RangeKey; palette: string[]; agent: boolean }) {
  const t = useT();
  const id = useId();
  const res = useSeries("proc_cpu_percent", range, host);
  const rows = useMemo(() => rankProcesses(res.data), [res.data]);
  const series: ChartSeries[] = useMemo(
    () => rows.slice(0, CHART_LINES).map((r, i) => ({ name: r.container ? `${r.proc} · ${r.container}` : r.proc, color: palette[i % palette.length] ?? "", points: r.points })),
    [rows, palette],
  );
  const when = useMemo(() => {
    const long = range === "7d" || range === "30d";
    return new Intl.DateTimeFormat(formatLocale(), long ? { weekday: "short", day: "numeric", hour: "2-digit", minute: "2-digit" } : { hour: "2-digit", minute: "2-digit" });
  }, [range]);

  // Hosts reported by an integration have no process data: say nothing.
  if (!agent && rows.length === 0) return null;

  const title = t("host.procs.title");
  return (
    <section className="panel" aria-labelledby={`${id}-h`} style={{ display: "flex", flexDirection: "column", gap: 12, minWidth: 0 }}>
      <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
        <h2 id={`${id}-h`} style={{ margin: 0, fontSize: 16, fontWeight: 600 }}>
          {title}
        </h2>
        <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{[range, res.data ? RES_LABEL[res.data.resolution] : "", t("host.procs.sub")].filter(Boolean).join(" · ")}</span>
      </div>
      {res.error ? (
        <p role="alert" style={{ margin: 0, color: "var(--status-critical-ink)", fontSize: 13 }}>
          {loadErrorText(res.error)}
        </p>
      ) : !res.data ? (
        <div className="skeleton" style={{ height: 200, borderRadius: 8 }} />
      ) : rows.length === 0 ? (
        <p style={{ margin: 0, color: "var(--text-muted)", fontSize: 13 }}>{t("host.procs.empty")}</p>
      ) : (
        <>
          <TimeChart series={series} format={pct} yRange={[0, 100]} label={title} />
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th scope="col">{t("host.procs.process")}</th>
                  <th scope="col" className="r">
                    {t("host.procs.avg")}
                  </th>
                  <th scope="col" className="r">
                    {t("host.procs.peak")}
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.slice(0, TABLE_ROWS).map((r, i) => (
                  <tr key={r.key}>
                    <th scope="row" style={{ fontWeight: 500 }}>
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 8, minWidth: 0, overflowWrap: "anywhere" }}>
                        {i < CHART_LINES && <span aria-hidden="true" style={{ width: 10, height: 10, borderRadius: 3, flex: "none", background: palette[i % palette.length] }} />}
                        <span>
                          {r.proc}
                          {r.container && (
                            <span className="muted" style={{ fontSize: 12, fontWeight: 400 }}>
                              {" "}
                              · {t("host.procs.inContainer", { name: r.container })}
                            </span>
                          )}
                        </span>
                      </span>
                    </th>
                    <td className="r num">{pct(r.avg)}</td>
                    <td className="r num">
                      {pct(r.peak)}
                      {r.peakAt > 0 && (
                        <span className="muted" style={{ display: "block", fontSize: 12 }}>
                          {t("host.procs.at", { time: when.format(new Date(r.peakAt * 1000)) })}
                        </span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </section>
  );
}
