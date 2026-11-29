import { useEffect, useMemo, useState } from "react";
import { avgByTime, RANGES, sumByTime, useLiveHosts, useSeries, type HostSnapshot, type RangeKey, type SeriesResponse } from "./api";
import { bitrate, bitrateText, bytes, bytesText, duration, percent } from "./format";
import { t } from "./i18n";
import { HostCard } from "./components/HostCard";
import { AlertIcon } from "./components/Icons";
import { KpiTile } from "./components/KpiTile";
import { Sidebar } from "./components/Sidebar";
import { TimeChart, type ChartSeries } from "./components/TimeChart";

const SERIES_VARS = ["--series-1", "--series-2", "--series-3", "--series-4", "--series-5", "--series-6", "--series-7", "--series-8"];

function useCssColors(names: string[], theme: string): string[] {
  return useMemo(() => {
    const cs = getComputedStyle(document.documentElement);
    return names.map((n) => cs.getPropertyValue(n).trim());
    // theme is a dependency on purpose: colours change with it
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [names.join(), theme]);
}

function useTheme(): [string, (v: string) => void] {
  const [theme, setTheme] = useState(() => {
    try {
      return localStorage.getItem("orbitale.theme") ?? "dark";
    } catch {
      return "dark";
    }
  });
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("orbitale.theme", theme);
    } catch {
      /* storage may be unavailable */
    }
  }, [theme]);
  return [theme, setTheme];
}

function useNow(offset: number): number {
  const [now, setNow] = useState(() => Date.now() / 1000 + offset);
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now() / 1000 + offset), 5000);
    return () => window.clearInterval(id);
  }, [offset]);
  return now;
}

/** Colour follows the host, not its rank: assigned by name order, stable while hosts stay. */
function hostColors(hosts: HostSnapshot[], palette: string[]): Map<string, string> {
  return new Map(hosts.map((h, i) => [h.name, palette[i % palette.length] ?? "currentColor"]));
}

function toChartSeries(res: SeriesResponse | null, colors: Map<string, string>): ChartSeries[] {
  if (!res) return [];
  return res.series
    .filter((s) => (s.points?.length ?? 0) > 0)
    .map((s) => ({ name: s.host, color: colors.get(s.host) ?? "currentColor", points: s.points ?? [] }));
}

function ChartCard({ title, sub, children, error, empty }: { title: string; sub: string; children: React.ReactNode; error: string | null; empty: boolean }) {
  return (
    <section className="card" aria-label={title} style={{ padding: 20, display: "flex", flexDirection: "column", gap: 12, minWidth: 0 }}>
      <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
        <h2 style={{ margin: 0, fontSize: 16, fontWeight: 600 }}>{title}</h2>
        <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{sub}</span>
      </div>
      {error ? (
        <p role="alert" style={{ margin: 0, color: "var(--status-critical-ink)", fontSize: 13 }}>
          {t.loadError(error)}
        </p>
      ) : empty ? (
        <p style={{ margin: 0, color: "var(--text-muted)", fontSize: 13, minHeight: 120 }}>{t.noData}</p>
      ) : (
        children
      )}
    </section>
  );
}

function EmptyState() {
  const cmd = `docker run -d --name orbitale-agent --restart unless-stopped \\
  --pid host --network host \\
  -v /:/host/root:ro -v /proc:/host/proc:ro -v /sys:/host/sys:ro \\
  -v /var/run/docker.sock:/var/run/docker.sock:ro \\
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ROOT=/host/root \\
  -e ORBITALE_SERVER=${window.location.origin} \\
  -e ORBITALE_TOKEN=<your-agent-token> \\
  --entrypoint /orbitale-agent <image>`;
  return (
    <section className="card" style={{ padding: 28, display: "flex", flexDirection: "column", gap: 14, maxWidth: 760 }}>
      <h2 style={{ margin: 0, fontSize: 20 }}>{t.emptyTitle}</h2>
      <p style={{ margin: 0, color: "var(--text-secondary)", lineHeight: 1.55 }}>{t.emptyBody}</p>
      <pre className="num" style={{ margin: 0, padding: 16, borderRadius: 12, background: "var(--surface-0)", border: "1px solid var(--border)", fontSize: 12, lineHeight: 1.6, overflowX: "auto" }}>
        {cmd}
      </pre>
      <p style={{ margin: 0, color: "var(--text-muted)", fontSize: 13 }}>{t.emptyHint}</p>
    </section>
  );
}

export default function App() {
  const [theme, setTheme] = useTheme();
  const [range, setRange] = useState<RangeKey>(() => {
    try {
      const r = localStorage.getItem("orbitale.range") as RangeKey | null;
      return r && RANGES.includes(r) ? r : "6h";
    } catch {
      return "6h";
    }
  });
  useEffect(() => {
    try {
      localStorage.setItem("orbitale.range", range);
    } catch {
      /* ignore */
    }
  }, [range]);

  const { hosts, status, serverOffset } = useLiveHosts();
  const now = useNow(serverOffset);
  const palette = useCssColors(SERIES_VARS, theme);
  const [accent] = useCssColors(["--accent"], theme);
  const cpu = useSeries("cpu_usage_percent", range);
  const mem = useSeries("mem_used_percent", range);
  const net = useSeries("net_rx_bits_per_sec", range);

  const list = hosts ?? [];
  const colors = hostColors(list, palette);
  const online = list.filter((h) => h.online);
  const offline = list.filter((h) => !h.online);

  const avgCpu = online.length ? online.reduce((a, h) => a + h.cpuPercent, 0) / online.length : 0;
  const memUsed = online.reduce((a, h) => a + h.memUsedBytes, 0);
  const memTotal = online.reduce((a, h) => a + h.info.memTotalBytes, 0);
  const rx = online.reduce((a, h) => a + h.netRxBitsPerSec, 0);
  const tx = online.reduce((a, h) => a + h.netTxBitsPerSec, 0);
  const cores = online.reduce((a, h) => a + h.info.cpus, 0);
  const memB = bytes(memUsed);
  const rxB = bitrate(rx);

  const cpuSeries = useMemo(() => toChartSeries(cpu.data, colors), [cpu.data, palette.join(), list.map((h) => h.name).join()]); // eslint-disable-line react-hooks/exhaustive-deps
  const memSeries = useMemo(() => toChartSeries(mem.data, colors), [mem.data, palette.join(), list.map((h) => h.name).join()]); // eslint-disable-line react-hooks/exhaustive-deps
  const loading = hosts === null;
  const resLabel = cpu.data ? { raw: "10 s", "1m": "1 min", "1h": "1 h" }[cpu.data.resolution] : "";

  return (
    <div style={{ minHeight: "100vh", display: "flex", flexWrap: "wrap" }}>
      <Sidebar hostCount={list.length} online={online.length} status={status} />
      <main style={{ flex: "999 1 560px", minWidth: 0, padding: "28px 32px 48px", display: "flex", flexDirection: "column", gap: 24, maxWidth: 1440 }}>
        <header style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 16 }}>
          <div style={{ display: "flex", flexDirection: "column", gap: 4, marginRight: "auto" }}>
            <h1 style={{ margin: 0, fontSize: 26, fontWeight: 600, letterSpacing: "-0.02em" }}>{t.overview}</h1>
            <p style={{ margin: 0, fontSize: 13, color: "var(--text-muted)" }}>{t.subtitle(list.length)}</p>
          </div>
          <div className="segmented" role="group" aria-label={t.timeRange}>
            {RANGES.map((r) => (
              <button key={r} aria-pressed={r === range} onClick={() => setRange(r)}>
                {r}
              </button>
            ))}
          </div>
          <button className="btn" onClick={() => setTheme(theme === "dark" ? "light" : "dark")} aria-label="Toggle theme">
            {theme === "dark" ? "☀" : "☾"}
          </button>
        </header>

        {status === "reconnecting" && (
          <div role="status" style={{ display: "flex", alignItems: "center", gap: 10, padding: "12px 16px", borderRadius: 12, background: "rgb(251 179 21 / .10)", border: "1px solid rgb(251 179 21 / .35)", color: "var(--status-warning-ink)" }}>
            <AlertIcon />
            {t.reconnecting}
          </div>
        )}
        {offline.map((h) => (
          <div key={h.name} role="alert" style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 12, padding: "12px 16px", borderRadius: 12, background: "rgb(220 60 61 / .10)", border: "1px solid rgb(220 60 61 / .35)" }}>
            <span style={{ color: "var(--status-critical-ink)", display: "inline-flex" }}>
              <AlertIcon />
            </span>
            <strong style={{ fontSize: 14 }}>{t.hostOffline(h.name)}</strong>
            <span className="num" style={{ fontSize: 12, color: "var(--text-secondary)" }}>
              {t.noUpdateSince(duration(now - h.lastSeen))}
            </span>
          </div>
        ))}

        {!loading && list.length === 0 ? (
          <EmptyState />
        ) : (
          <>
            <section aria-label="KPI" style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 16 }}>
              <KpiTile label={t.labCpu} value={percent(avgCpu)} unit="%" sub={t.cores(cores)} color={palette[0] ?? accent ?? ""} points={avgByTime(cpu.data)} loading={loading} />
              <KpiTile label={t.memory} value={memB.value} unit={memB.unit} sub={t.ofTotal(bytesText(memTotal))} color={palette[1] ?? ""} points={avgByTime(mem.data)} loading={loading} />
              <KpiTile label={t.networkTraffic} value={rxB.value} unit={rxB.unit} sub={`↓ ${bitrateText(rx)} · ↑ ${bitrateText(tx)}`} color={palette[2] ?? ""} points={sumByTime(net.data)} loading={loading} />
              <KpiTile label={t.hostsOnline} value={`${online.length}/${list.length}`} sub={offline.length ? offline.map((h) => h.name).join(", ") : t.online} color={palette[5] ?? ""} loading={loading} />
            </section>

            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(420px, 1fr))", gap: 16 }}>
              <ChartCard title={t.cpuByHost} sub={`${range} · ${resLabel}`} error={cpu.error} empty={!!cpu.data && cpuSeries.length === 0}>
                <TimeChart series={cpuSeries} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} label={t.cpuByHost} />
              </ChartCard>
              <ChartCard title={t.memByHost} sub={`${range} · ${resLabel}`} error={mem.error} empty={!!mem.data && memSeries.length === 0}>
                <TimeChart series={memSeries} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} label={t.memByHost} />
              </ChartCard>
            </div>

            <section aria-labelledby="h-hosts" style={{ display: "flex", flexDirection: "column", gap: 12 }}>
              <h2 id="h-hosts" style={{ margin: 0, fontSize: 16, fontWeight: 600 }}>
                {t.hosts}
              </h2>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(300px, 1fr))", gap: 16 }}>
                {loading
                  ? [0, 1, 2].map((i) => <div key={i} className="card skeleton" style={{ height: 220 }} />)
                  : list.map((h) => <HostCard key={h.name} host={h} color={colors.get(h.name) ?? ""} now={now} />)}
              </div>
            </section>
          </>
        )}
      </main>
    </div>
  );
}
