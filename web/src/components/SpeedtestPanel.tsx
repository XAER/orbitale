import { useId, useMemo } from "react";
import { useSpeedtestHistory, type RangeKey, type SpeedtestPoint, type ValueSet } from "../api";
import { bitrateText, decimal } from "../format";
import { useDuration, useT } from "../i18n";
import { TimeChart, type ChartSeries } from "./TimeChart";
import { loadErrorText } from "./Auth";

/** Speed tests run every hour or so: shorter ranges would hold one dot at most. */
function historyRange(range: RangeKey): RangeKey {
  return range === "1h" || range === "6h" ? "24h" : range;
}

const mbit = (v: number) => bitrateText(v * 1e6);
const ms = (v: number) => `${decimal(v, v < 10 ? 1 : 0)} ms`;

function stats(points: SpeedtestPoint[], pick: (p: SpeedtestPoint) => number | undefined) {
  const xs = points.map(pick).filter((x): x is number => x != null);
  if (xs.length === 0) return null;
  return { avg: xs.reduce((a, b) => a + b, 0) / xs.length, min: Math.min(...xs), max: Math.max(...xs) };
}

function series(points: SpeedtestPoint[], name: string, color: string, pick: (p: SpeedtestPoint) => number | undefined): ChartSeries {
  return {
    name,
    color,
    points: points.flatMap((p) => {
      const v = pick(p);
      return v == null ? [] : [{ t: p.t, v, min: v, max: v }];
    }),
  };
}

/**
 * Speedtest Tracker on the Network page: the latest test from the live
 * values, then averages and charts over the range read from the service.
 */
export function SpeedtestPanel({ set, range, palette, now }: { set: ValueSet; range: RangeKey; palette: string[]; now: number }) {
  const t = useT();
  const duration = useDuration();
  const id = useId();
  const span = historyRange(range);
  const { data, error } = useSpeedtestHistory(set.instance, span);

  const value = (key: string) => set.values.find((v) => v.key === key);
  const latest = { download: value("download")?.number, upload: value("upload")?.number, ping: value("ping")?.number };
  const testedAt = value("tested_at")?.value;
  const testedTs = testedAt ? Date.parse(testedAt) / 1000 : NaN;
  const health = value("healthy");
  const problem = health?.state === "on" ? health.value : null;

  const points = data?.points ?? [];
  const ok = points.filter((p) => !p.failed);
  const failed = points.length - ok.length;
  const unhealthy = ok.filter((p) => p.unhealthy).length;
  const lastServer = [...ok].reverse().find((p) => p.server)?.server;
  const dl = stats(ok, (p) => p.download);
  const ul = stats(ok, (p) => p.upload);
  const ping = stats(ok, (p) => p.ping);

  const charts = useMemo(
    () => [
      { title: t("speedtest.downloadChart"), format: mbit, series: [series(ok, t("metric.download"), palette[0] ?? "currentColor", (p) => p.download)] },
      { title: t("speedtest.uploadChart"), format: mbit, series: [series(ok, t("metric.upload"), palette[1] ?? "currentColor", (p) => p.upload)] },
      {
        title: t("speedtest.pingChart"),
        format: ms,
        series: [series(ok, t("speedtest.ping"), palette[2] ?? "currentColor", (p) => p.ping), series(ok, t("speedtest.jitter"), palette[3] ?? "currentColor", (p) => p.jitter)],
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [data, palette, t],
  );

  const sub = [
    Number.isFinite(testedTs) ? t("speedtest.lastTest", { ago: duration(Math.max(0, now - testedTs)) }) : t("speedtest.noTestYet"),
    lastServer ? t("speedtest.server", { server: lastServer }) : null,
  ]
    .filter(Boolean)
    .join(" · ");
  const chartSub = `${span} · ${t("speedtest.tests", { count: points.length })}${span !== range ? ` · ${t("speedtest.minRange")}` : ""}`;

  const avgLine = (s: { avg: number; min: number } | null, fmt: (v: number) => string) => (s ? t("speedtest.avgMin", { avg: fmt(s.avg), min: fmt(s.min) }) : null);

  return (
    <section className="panel speedtest" aria-labelledby={id}>
      <div className="speedtest-head">
        <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
          <h2 id={id} style={{ margin: 0, fontSize: 16, fontWeight: 600 }}>
            {/speedtest/i.test(set.name) ? set.name : t("speedtest.title", { name: set.name })}
          </h2>
          <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{sub}</span>
        </div>
        {problem && (
          <span className="pill" data-state="offline">
            {problem === "failed" ? t("speedtest.lastFailed") : t("speedtest.lastUnhealthy")}
          </span>
        )}
      </div>

      <dl className="dns-stats">
        <div>
          <dt>↓ {t("metric.download")}</dt>
          <dd className="num">
            {latest.download != null ? mbit(latest.download) : "–"}
            <small>{avgLine(dl, mbit) ?? " "}</small>
          </dd>
        </div>
        <div>
          <dt>↑ {t("metric.upload")}</dt>
          <dd className="num">
            {latest.upload != null ? mbit(latest.upload) : "–"}
            <small>{avgLine(ul, mbit) ?? " "}</small>
          </dd>
        </div>
        <div>
          <dt>{t("speedtest.ping")}</dt>
          <dd className="num">
            {latest.ping != null ? ms(latest.ping) : "–"}
            <small>{ping ? t("speedtest.avgMax", { avg: ms(ping.avg), max: ms(ping.max) }) : " "}</small>
          </dd>
        </div>
        <div>
          <dt>{t("speedtest.testsLabel", { range: span })}</dt>
          <dd className="num">
            {data && !data.unsupported ? decimal(points.length, 0) : "–"}
            <small>{data && !data.unsupported ? [t("speedtest.failed", { count: failed }), t("speedtest.unhealthy", { count: unhealthy })].join(" · ") : " "}</small>
          </dd>
        </div>
      </dl>

      {error ? (
        <p role="alert" style={{ margin: 0, color: "var(--status-critical-ink)", fontSize: 13 }}>
          {loadErrorText(error)}
        </p>
      ) : !data ? (
        <p className="muted" style={{ margin: 0, fontSize: 13 }} aria-live="polite">
          {t("speedtest.loading")}
        </p>
      ) : data.unsupported ? (
        <p className="notice" style={{ margin: 0 }}>
          {t("speedtest.unsupported")}
        </p>
      ) : ok.length === 0 ? (
        <p className="muted" style={{ margin: 0, fontSize: 13 }}>
          {points.length > 0 ? t("speedtest.allFailed") : t("speedtest.noTests")}
        </p>
      ) : (
        <div className="grid-charts speedtest-charts">
          {charts.map((c) => (
            <figure key={c.title} className="speedtest-chart">
              <figcaption>
                <span>{c.title}</span>
                <small>{chartSub}</small>
              </figcaption>
              <TimeChart series={c.series} format={c.format} label={c.title} dots height={200} />
            </figure>
          ))}
        </div>
      )}
    </section>
  );
}
