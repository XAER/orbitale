import { useMemo, type ReactNode } from "react";
import { avgByTime, sumByTime, useSeries, type SeriesResponse } from "../api";
import { HostCard } from "../components/HostCard";
import { KpiTile } from "../components/KpiTile";
import { QuickLinks } from "../components/QuickLinks";
import { Widgets } from "../components/Widgets";
import { ChartCard, PageHeader, RES_LABEL } from "../components/Page";
import { TimeChart, type ChartSeries } from "../components/TimeChart";
import { bitrate, bitrateText, bytes, bytesText, percent } from "../format";
import { AlertIcon } from "../components/Icons";
import { storageProblems } from "../components/StoragePanel";
import { decimal } from "../format";
import { useAuth } from "../auth";
import { useDuration, useT } from "../i18n";
import type { Lab } from "../lab";
import { Link } from "../router";

export function toChartSeries(res: SeriesResponse | null, colors: Map<string, string>): ChartSeries[] {
  if (!res) return [];
  return res.series.filter((s) => (s.points?.length ?? 0) > 0).map((s) => ({ name: s.host, color: colors.get(s.host) ?? "currentColor", points: s.points ?? [] }));
}

function EmptyState() {
  const t = useT();
  const cmd = `docker run -d --name orbitale-agent --restart unless-stopped \\
  --pid host --network host --user 0:0 \\
  -v /:/host/root:ro -v /proc:/host/proc:ro -v /sys:/host/sys:ro \\
  -v /var/run/docker.sock:/var/run/docker.sock:ro \\
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ROOT=/host/root \\
  -e ORBITALE_SERVER=${window.location.origin} \\
  -e ORBITALE_TOKEN=<your-agent-token> \\
  --entrypoint /orbitale-agent <image>`;
  return (
    <section className="card" style={{ padding: 28, display: "flex", flexDirection: "column", gap: 14, maxWidth: 760 }}>
      <h2 style={{ margin: 0, fontSize: 20 }}>{t("overview.emptyTitle")}</h2>
      <p style={{ margin: 0, color: "var(--text-secondary)", lineHeight: 1.55 }}>{t("overview.emptyBody")}</p>
      <div>
        <Link href="/integrations" className="btn btn-primary">
          {t("overview.emptyCta")}
        </Link>
      </div>
      <details className="agent-details">
        <summary>{t("overview.agentTitle")}</summary>
        <p style={{ margin: "10px 0", color: "var(--text-secondary)", lineHeight: 1.55 }}>{t("overview.emptyAgentBody")}</p>
        <pre className="num" style={{ margin: 0, padding: 16, borderRadius: 12, background: "var(--surface-0)", border: "1px solid var(--border)", fontSize: 12, lineHeight: 1.6, overflowX: "auto" }}>
          {cmd}
        </pre>
        <p style={{ margin: "10px 0 0", color: "var(--text-muted)", fontSize: 13 }}>{t("overview.emptyHint")}</p>
      </details>
    </section>
  );
}

export function Overview({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  const { hosts, guests, colors, palette, range, now } = lab;
  const guestList = guests ?? [];
  const guestsUp = guestList.filter((g) => g.status === "running").length;
  const monitors = lab.monitors ?? [];
  const servicesDown = monitors.filter((m) => m.status === "down").length;
  const containers = lab.containers ?? [];
  const dns = lab.dns?.[0];
  const cpu = useSeries("cpu_usage_percent", range);
  const mem = useSeries("mem_used_percent", range);
  const net = useSeries("net_rx_bits_per_sec", range);

  const list = hosts ?? [];
  const online = list.filter((h) => h.online);
  const offline = list.filter((h) => !h.online);
  const loading = hosts === null;

  // Hosts that do not report usage (e.g. TrueNAS) would pull averages down.
  const withCpu = online.filter((h) => !h.noCpu);
  const withMem = online.filter((h) => !h.noMem);
  const avgCpu = withCpu.length ? withCpu.reduce((a, h) => a + h.cpuPercent, 0) / withCpu.length : 0;
  const memUsed = withMem.reduce((a, h) => a + h.memUsedBytes, 0);
  const memTotal = withMem.reduce((a, h) => a + h.info.memTotalBytes, 0);
  const rx = online.reduce((a, h) => a + h.netRxBitsPerSec, 0);
  const tx = online.reduce((a, h) => a + h.netTxBitsPerSec, 0);
  const cores = withCpu.reduce((a, h) => a + h.info.cpus, 0);
  const memB = bytes(memUsed);
  const rxB = bitrate(rx);

  const cpuSeries = useMemo(() => toChartSeries(cpu.data, colors), [cpu.data, colors]);
  const memSeries = useMemo(() => toChartSeries(mem.data, colors), [mem.data, colors]);
  const sub = `${range} · ${cpu.data ? RES_LABEL[cpu.data.resolution] : ""}`;

  return (
    <>
      <PageHeader title={t("overview.title")} subtitle={t("overview.subtitle", { count: list.length })}>
        {actions}
      </PageHeader>
      {offline.length > 0 && <OfflineBanners lab={lab} />}
      <ServicesDownBanner lab={lab} />
      <StorageBanners lab={lab} />
      <Widgets lab={lab} />
      <QuickLinks />
      {!loading && list.length === 0 ? (
        <EmptyState />
      ) : (
        <>
          <section aria-label="KPI" className="grid-kpi">
            <KpiTile label={t("overview.labCpu")} value={percent(avgCpu)} unit="%" sub={t("common.cores", { count: cores })} color={palette[0] ?? ""} points={avgByTime(cpu.data)} loading={loading} />
            <KpiTile
              label={t("metric.memory")}
              value={memB.value}
              unit={memB.unit}
              sub={t("common.ofTotal", { total: bytesText(memTotal) })}
              color={palette[1] ?? ""}
              points={avgByTime(mem.data)}
              loading={loading}
            />
            <KpiTile
              label={t("metric.network")}
              value={rxB.value}
              unit={rxB.unit}
              sub={`↓ ${bitrateText(rx)} · ↑ ${bitrateText(tx)}`}
              color={palette[2] ?? ""}
              points={sumByTime(net.data)}
              loading={loading}
            />
            <KpiTile
              label={t("overview.hostsOnline")}
              value={`${online.length}/${list.length}`}
              sub={offline.length ? offline.map((h) => h.name).join(", ") : t("status.online")}
              color={palette[5] ?? ""}
              loading={loading}
            />
            {guestList.length > 0 && (
              <KpiTile
                label={t("overview.guestsRunning")}
                value={`${guestsUp}/${guestList.length}`}
                sub={t("overview.guestsSub", { vms: guestList.filter((g) => g.kind === "vm").length, lxc: guestList.filter((g) => g.kind === "lxc").length })}
                color={palette[3] ?? ""}
                loading={loading}
              />
            )}
            {monitors.length > 0 && (
              <KpiTile
                label={t("overview.servicesUp")}
                value={`${monitors.filter((m) => m.status === "up").length}/${monitors.length}`}
                sub={servicesDown ? t("overview.servicesDown", { count: servicesDown }) : t("overview.servicesAllUp")}
                color={palette[4] ?? ""}
                loading={loading}
              />
            )}
            {containers.length > 0 && (
              <KpiTile
                label={t("overview.containersRunning")}
                value={`${containers.filter((c) => c.state === "running").length}/${containers.length}`}
                sub={t("overview.containersSub", { count: new Set(containers.map((c) => c.environment)).size })}
                color={palette[6] ?? ""}
                loading={loading}
              />
            )}
            {dns && (
              <KpiTile
                label={t("overview.dnsBlocked")}
                value={decimal(dns.queries > 0 ? (dns.blocked / dns.queries) * 100 : 0, 1)}
                unit="%"
                sub={t("overview.dnsBlockedSub", { queries: decimal(dns.queries, 0) })}
                color={palette[7] ?? ""}
                points={(dns.hourlyBlocked ?? []).map((v, i) => ({ t: i, v, min: v, max: v }))}
                loading={loading}
              />
            )}
          </section>

          <div className="grid-charts">
            <ChartCard title={t("overview.cpuByHost")} sub={sub} error={cpu.error} empty={!!cpu.data && cpuSeries.length === 0}>
              <TimeChart series={cpuSeries} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} label={t("overview.cpuByHost")} />
            </ChartCard>
            <ChartCard title={t("overview.memByHost")} sub={sub} error={mem.error} empty={!!mem.data && memSeries.length === 0}>
              <TimeChart series={memSeries} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} label={t("overview.memByHost")} />
            </ChartCard>
          </div>

          <section aria-labelledby="h-hosts" style={{ display: "flex", flexDirection: "column", gap: 12 }}>
            <h2 id="h-hosts" className="section-title">
              {t("nav.hosts")}
            </h2>
            <div className="grid-hosts">
              {loading
                ? [0, 1, 2].map((i) => <div key={i} className="card skeleton" style={{ height: 220 }} />)
                : list.map((h) => <HostCard key={h.name} host={h} color={colors.get(h.name) ?? ""} now={now} />)}
            </div>
          </section>
        </>
      )}
    </>
  );
}

/** One banner for every monitor that is down, linking to the Services page. */
export function ServicesDownBanner({ lab }: { lab: Lab }) {
  const t = useT();
  const down = (lab.monitors ?? []).filter((m) => m.status === "down");
  if (down.length === 0) return null;
  return (
    <div
      role="alert"
      style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 12, padding: "12px 16px", borderRadius: 12, background: "rgb(220 60 61 / .10)", border: "1px solid rgb(220 60 61 / .35)" }}
    >
      <span style={{ color: "var(--status-critical-ink)", display: "inline-flex" }}>
        <AlertIcon />
      </span>
      <strong style={{ fontSize: 14 }}>{t("overview.servicesDownBanner", { count: down.length, names: down.map((m) => m.name).join(", ") })}</strong>
      <Link href="/services" className="row-link" style={{ fontSize: 13 }}>
        {t("services.title")}
      </Link>
    </div>
  );
}

/** A banner for each NAS with a volume or disk that is not healthy. */
export function StorageBanners({ lab }: { lab: Lab }) {
  const t = useT();
  return (
    <>
      {(lab.storage ?? []).map((s) => {
        const names = storageProblems(s);
        if (names.length === 0) return null;
        return (
          <div
            key={s.instance + s.host}
            role="alert"
            style={{
              display: "flex",
              flexWrap: "wrap",
              alignItems: "center",
              gap: 12,
              padding: "12px 16px",
              borderRadius: 12,
              background: "color-mix(in srgb, var(--status-warning) 12%, transparent)",
              border: "1px solid color-mix(in srgb, var(--status-warning) 45%, transparent)",
            }}
          >
            <span style={{ color: "var(--status-warning-ink)", display: "inline-flex" }}>
              <AlertIcon />
            </span>
            <strong style={{ fontSize: 14 }}>{t("overview.storageBanner", { count: names.length, host: s.host, names: names.join(", ") })}</strong>
            <Link href={`/hosts/${encodeURIComponent(s.host)}`} className="row-link" style={{ fontSize: 13 }}>
              {t("storage.title")}
            </Link>
          </div>
        );
      })}
    </>
  );
}

export function OfflineBanners({ lab }: { lab: Lab }) {
  const t = useT();
  const duration = useDuration();
  const isAdmin = useAuth().status?.authenticated === true;
  return (
    <>
      {(lab.hosts ?? [])
        .filter((h) => !h.online)
        .map((h) => (
          <div
            key={h.name}
            role="alert"
            style={{
              display: "flex",
              flexWrap: "wrap",
              alignItems: "center",
              gap: 12,
              padding: "12px 16px",
              borderRadius: 12,
              background: "rgb(220 60 61 / .10)",
              border: "1px solid rgb(220 60 61 / .35)",
            }}
          >
            <span style={{ color: "var(--status-critical-ink)", display: "inline-flex" }}>
              <AlertIcon />
            </span>
            <strong style={{ fontSize: 14 }}>{t("status.hostOffline", { name: h.name })}</strong>
            <span className="num" style={{ fontSize: 12, color: "var(--text-secondary)" }}>
              {t("status.noUpdateSince", { ago: duration(lab.now - h.lastSeen) })}
            </span>
            {isAdmin && (
              <Link href={`/hosts/${encodeURIComponent(h.name)}#remove-host`} className="row-link" style={{ fontSize: 13, marginLeft: "auto" }}>
                {t("status.removeHost")}
              </Link>
            )}
          </div>
        ))}
    </>
  );
}
