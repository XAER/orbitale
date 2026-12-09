import { useCallback, useMemo, useState, type ReactNode } from "react";
import { avgByTime, sumByTime, useSeries, type SeriesResponse } from "../api";
import { HostCard } from "../components/HostCard";
import { Kpi, KpiStrip } from "../components/KpiTile";
import { QuickLinks } from "../components/QuickLinks";
import { Widgets } from "../components/Widgets";
import { ChartCard, PageHeader, RES_LABEL } from "../components/Page";
import { TimeChart, type ChartSeries } from "../components/TimeChart";
import { bitrate, bitrateText, bytes, bytesText, percent } from "../format";
import { AlertIcon, ArrowRightIcon, TriangleIcon } from "../components/Icons";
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
        <pre className="mono" style={{ margin: 0, padding: 16, borderRadius: 12, background: "var(--surface-0)", border: "1px solid var(--border)", fontSize: 12, lineHeight: 1.6, overflowX: "auto" }}>
          {cmd}
        </pre>
        <p style={{ margin: "10px 0 0", color: "var(--text-muted)", fontSize: 13 }}>{t("overview.emptyHint")}</p>
      </details>
    </section>
  );
}

export function Overview({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  const [setup, setSetup] = useState({ widgets: false, links: false });
  const [widgetEdit, setWidgetEdit] = useState(0);
  const [linkEdit, setLinkEdit] = useState(0);
  const onWidgetsEmpty = useCallback((e: boolean) => setSetup((s) => (s.widgets === e ? s : { ...s, widgets: e })), []);
  const onLinksEmpty = useCallback((e: boolean) => setSetup((s) => (s.links === e ? s : { ...s, links: e })), []);
  const { hosts, guests, colors, range, now } = lab;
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
      <Attention lab={lab} />
      <SetupLine
        widgetsEmpty={setup.widgets}
        linksEmpty={setup.links}
        onAddWidget={() => setWidgetEdit((n) => n + 1)}
        onAddLink={() => setLinkEdit((n) => n + 1)}
      />
      <Widgets lab={lab} onEmpty={onWidgetsEmpty} editRequest={widgetEdit} />
      <QuickLinks onEmpty={onLinksEmpty} editRequest={linkEdit} />
      {!loading && list.length === 0 ? (
        <EmptyState />
      ) : (
        <>
          <KpiStrip label={t("overview.readings")}>
            <Kpi label={t("overview.labCpu")} value={percent(avgCpu)} unit="%" sub={t("common.cores", { count: cores })} points={avgByTime(cpu.data)} loading={loading} />
            <Kpi label={t("metric.memory")} value={memB.value} unit={memB.unit} sub={t("common.ofTotal", { total: bytesText(memTotal) })} points={avgByTime(mem.data)} loading={loading} />
            <Kpi label={t("metric.network")} value={rxB.value} unit={rxB.unit} sub={`↓ ${bitrateText(rx)} · ↑ ${bitrateText(tx)}`} points={sumByTime(net.data)} loading={loading} />
            <Kpi
              label={t("overview.hostsOnline")}
              value={`${online.length}/${list.length}`}
              sub={offline.length ? offline.map((h) => h.name).join(", ") : t("status.online")}
              tone={offline.length ? "critical" : undefined}
              loading={loading}
            />
            {guestList.length > 0 && (
              <Kpi
                label={t("overview.guestsRunning")}
                value={`${guestsUp}/${guestList.length}`}
                sub={t("overview.guestsSub", { vms: guestList.filter((g) => g.kind === "vm").length, lxc: guestList.filter((g) => g.kind === "lxc").length })}
                loading={loading}
              />
            )}
            {monitors.length > 0 && (
              <Kpi
                label={t("overview.servicesUp")}
                value={`${monitors.filter((m) => m.status === "up").length}/${monitors.length}`}
                sub={servicesDown ? t("overview.servicesDown", { count: servicesDown }) : t("overview.servicesAllUp")}
                tone={servicesDown ? "critical" : undefined}
                loading={loading}
              />
            )}
            {containers.length > 0 && (
              <Kpi
                label={t("overview.containersRunning")}
                value={`${containers.filter((c) => c.state === "running").length}/${containers.length}`}
                sub={t("overview.containersSub", { count: new Set(containers.map((c) => c.environment)).size })}
                loading={loading}
              />
            )}
            {dns && (
              <Kpi
                label={t("overview.dnsBlocked")}
                value={decimal(dns.queries > 0 ? (dns.blocked / dns.queries) * 100 : 0, 1)}
                unit="%"
                sub={t("overview.dnsBlockedSub", { queries: decimal(dns.queries, 0) })}
                points={(dns.hourlyBlocked ?? []).map((v, i) => ({ t: i, v, min: v, max: v }))}
                loading={loading}
              />
            )}
          </KpiStrip>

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

/** A fresh Overview: one line that offers widgets and links, instead of two empty cards. */
function SetupLine({ widgetsEmpty, linksEmpty, onAddWidget, onAddLink }: { widgetsEmpty: boolean; linksEmpty: boolean; onAddWidget: () => void; onAddLink: () => void }) {
  const t = useT();
  if (!widgetsEmpty && !linksEmpty) return null;
  return (
    <p className="setup-line">
      <span>{t(widgetsEmpty && linksEmpty ? "overview.setup.both" : widgetsEmpty ? "overview.setup.widgets" : "overview.setup.links")}</span>
      {widgetsEmpty && (
        <button type="button" className="btn" onClick={onAddWidget}>
          + {t("widgets.add")}
        </button>
      )}
      {linksEmpty && (
        <button type="button" className="btn" onClick={onAddLink}>
          + {t("links.add")}
        </button>
      )}
    </p>
  );
}

type Problem = { key: string; level: "critical" | "warning"; text: string; note?: string; href?: string; link: string };

/** Everything that needs a look, critical first: hosts offline, services down, storage problems. */
function useProblems(lab: Lab): Problem[] {
  const t = useT();
  const duration = useDuration();
  const isAdmin = useAuth().status?.authenticated === true;
  const out: Problem[] = [];
  for (const h of (lab.hosts ?? []).filter((h) => !h.online)) {
    out.push({
      key: `host-${h.name}`,
      level: "critical",
      text: t("status.hostOffline", { name: h.name }),
      note: t("status.noUpdateSince", { ago: duration(lab.now - h.lastSeen) }),
      href: `/hosts/${encodeURIComponent(h.name)}${isAdmin ? "#remove-host" : ""}`,
      link: isAdmin ? t("status.removeHost") : t("overview.attention.openHost", { name: h.name }),
    });
  }
  const down = (lab.monitors ?? []).filter((m) => m.status === "down");
  if (down.length > 0) {
    out.push({
      key: "services",
      level: "critical",
      text: t("overview.servicesDownBanner", { count: down.length, names: down.map((m) => m.name).join(", ") }),
      href: "/services",
      link: t("overview.attention.openServices"),
    });
  }
  for (const s of lab.storage ?? []) {
    const names = storageProblems(s);
    if (names.length === 0) continue;
    const broken = [...s.volumes, ...s.disks].some((x) => x.status === "crashed" || x.status === "failing" || ("smart" in x && x.smart === "failing"));
    out.push({
      key: `storage-${s.instance}-${s.host}`,
      level: broken ? "critical" : "warning",
      text: t("overview.storageBanner", { count: names.length, host: s.host, names: names.join(", ") }),
      href: `/hosts/${encodeURIComponent(s.host)}`,
      link: t("overview.attention.openHost", { name: s.host }),
    });
  }
  return out.sort((a, b) => (a.level === b.level ? 0 : a.level === "critical" ? -1 : 1));
}

/** One block at the top of Overview listing every problem; hidden when there is none. */
export function Attention({ lab }: { lab: Lab }) {
  const t = useT();
  const problems = useProblems(lab);
  return (
    <section className="attention" aria-labelledby="h-attention" hidden={problems.length === 0}>
      <h2 id="h-attention" className="attention-title">
        {t("overview.attention.title")} <span className="num">{problems.length}</span>
      </h2>
      <ul aria-live="polite">
        {problems.map((p) => (
          <li key={p.key} data-level={p.level}>
            <span className="attention-icon">{p.level === "critical" ? <AlertIcon size={16} /> : <TriangleIcon size={16} />}</span>
            <span className="visually-hidden">{t(`overview.attention.${p.level}`)}: </span>
            <span className="attention-text">
              <strong>{p.text}</strong>
              {p.note && <span className="muted"> · {p.note}</span>}
            </span>
            {p.href && (
              <Link href={p.href} className="attention-link">
                {p.link}
                <ArrowRightIcon size={14} />
              </Link>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
