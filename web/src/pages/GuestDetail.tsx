import { useMemo, type ReactNode } from "react";
import { combineByHost, useSeries, type Guest, type RangeKey } from "../api";
import { GuestKind, GuestStatus } from "../components/Guests";
import { Meter } from "../components/HostCard";
import { ChartCard, PageHeader, RES_LABEL } from "../components/Page";
import { TimeChart, type ChartSeries } from "../components/TimeChart";
import { bitrateText, bytesText, percent } from "../format";
import { useDuration, useT } from "../i18n";
import type { Lab } from "../lab";
import { Link } from "../router";

function GuestChart({ guest, metric, range, title, color, format, yRange }: { guest: Guest; metric: string; range: RangeKey; title: string; color: string; format: (v: number) => string; yRange?: [number, number] }) {
  const res = useSeries(metric, range, guest.node, { guest: guest.id });
  const series: ChartSeries[] = useMemo(() => combineByHost(res.data).map((s) => ({ name: guest.name, color, points: s.points })), [res.data, color, guest.name]);
  return (
    <ChartCard title={title} sub={`${range} · ${res.data ? RES_LABEL[res.data.resolution] : ""}`} error={res.error} empty={!!res.data && series.length === 0}>
      <TimeChart series={series} format={format} yRange={yRange} label={title} />
    </ChartCard>
  );
}

function GuestNetChart({ guest, range, palette }: { guest: Guest; range: RangeKey; palette: string[] }) {
  const t = useT();
  const rx = useSeries("guest_net_rx_bits_per_sec", range, guest.node, { guest: guest.id });
  const tx = useSeries("guest_net_tx_bits_per_sec", range, guest.node, { guest: guest.id });
  const series: ChartSeries[] = useMemo(
    () => [
      ...combineByHost(rx.data).map((s) => ({ name: `↓ ${t("metric.download")}`, color: palette[0] ?? "", points: s.points })),
      ...combineByHost(tx.data).map((s) => ({ name: `↑ ${t("metric.upload")}`, color: palette[1] ?? "", points: s.points })),
    ],
    [rx.data, tx.data, palette, t],
  );
  const title = t("host.netHistory");
  return (
    <ChartCard title={title} sub={range} error={rx.error ?? tx.error} empty={!!rx.data && series.length === 0}>
      <TimeChart series={series} format={bitrateText} label={title} />
    </ChartCard>
  );
}

export function GuestDetail({ lab, id, actions }: { lab: Lab; id: string; actions: ReactNode }) {
  const t = useT();
  const duration = useDuration();
  const guest = lab.guests?.find((g) => g.id === id);
  const back = guest ? (
    <Link href={`/hosts/${encodeURIComponent(guest.node)}`} className="crumb">
      ← {guest.node}
    </Link>
  ) : (
    <Link href="/hosts" className="crumb">
      ← {t("nav.hosts")}
    </Link>
  );

  if (lab.guests === null) return <div className="card skeleton" style={{ height: 240 }} />;
  if (!guest) {
    return (
      <>
        <PageHeader title={t("guests.notFoundTitle")} before={back} />
        <p style={{ color: "var(--text-muted)" }}>{t("guests.notFound")}</p>
      </>
    );
  }

  const on = guest.status === "running";
  const color = lab.colors.get(guest.node) ?? lab.palette[0] ?? "";
  const agentHost = lab.hosts?.find((h) => h.name === guest.name && !h.info.source);
  const memPct = guest.memTotalBytes ? (guest.memUsedBytes / guest.memTotalBytes) * 100 : 0;
  const diskPct = guest.diskTotalBytes ? (guest.diskUsedBytes / guest.diskTotalBytes) * 100 : 0;
  const facts: [string, string][] = [
    [t("guests.id"), guest.nativeId],
    [t("guests.node"), guest.node],
    [t("metric.uptime"), on ? duration(guest.uptimeSeconds) : "–"],
    [`↓ ${t("metric.download")}`, on ? bitrateText(guest.netRxBitsPerSec) : "–"],
    [`↑ ${t("metric.upload")}`, on ? bitrateText(guest.netTxBitsPerSec) : "–"],
    [t("guests.diskSize"), guest.diskTotalBytes ? bytesText(guest.diskTotalBytes) : "–"],
  ];
  if (guest.tags?.length) facts.push([t("guests.tags"), guest.tags.join(", ")]);
  const subtitle = [t("guests.vcpus", { count: guest.cpus }), bytesText(guest.memTotalBytes), guest.source === "proxmox" ? "Proxmox VE" : guest.source].filter(Boolean).join(" · ");

  return (
    <>
      <PageHeader title={guest.name} subtitle={subtitle} before={back}>
        <GuestKind kind={guest.kind} />
        <GuestStatus status={guest.status} />
        {actions}
      </PageHeader>

      {agentHost && (
        <p className="notice" role="note">
          {t("guests.hasAgent")}{" "}
          <Link href={`/hosts/${encodeURIComponent(agentHost.name)}`}>{t("guests.openHost", { name: agentHost.name })}</Link>
        </p>
      )}

      <section className="card" style={{ padding: 20, display: "flex", flexDirection: "column", gap: 16 }} aria-label={t("host.details")}>
        <div style={{ display: "flex", flexDirection: "column", gap: 12, maxWidth: 560 }}>
          <Meter label={t("metric.cpu")} pct={on ? guest.cpuPercent : 0} text={on ? `${percent(guest.cpuPercent)}%` : "–"} />
          <Meter label={t("metric.ram")} pct={on ? memPct : 0} text={on ? bytesText(guest.memUsedBytes) : "–"} />
          {guest.diskUsedBytes > 0 && <Meter label={t("metric.disk")} pct={diskPct} text={bytesText(guest.diskUsedBytes)} />}
        </div>
        <dl className="dl-grid">
          {facts.map(([k, v]) => (
            <div key={k}>
              <dd className="num">{v || "–"}</dd>
              <dt>{k}</dt>
            </div>
          ))}
        </dl>
        {guest.kind === "vm" && guest.diskUsedBytes === 0 && <small style={{ color: "var(--text-muted)" }}>{t("guests.vmDiskHint")}</small>}
      </section>

      <div className="grid-charts">
        <GuestChart guest={guest} metric="guest_cpu_usage_percent" range={lab.range} title={t("host.cpuHistory")} color={color} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} />
        <GuestChart guest={guest} metric="guest_mem_used_percent" range={lab.range} title={t("host.memHistory")} color={color} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} />
        <GuestNetChart guest={guest} range={lab.range} palette={lab.palette} />
      </div>
    </>
  );
}
