import { useMemo, useState, type ReactNode } from "react";
import { api, combineByHost, useSeries, type RangeKey } from "../api";
import { useAuth } from "../auth";
import { errorText, FormError } from "../components/Auth";
import { GuestTable } from "../components/Guests";
import { Meter } from "../components/HostCard";
import { ChartCard, PageHeader, RES_LABEL } from "../components/Page";
import { StoragePanel } from "../components/StoragePanel";
import { TimeChart, type ChartSeries } from "../components/TimeChart";
import { TopProcesses } from "../components/TopProcesses";
import { bitrateText, bytesText, decimal, percent } from "../format";
import { useDuration, useT } from "../i18n";
import type { Lab } from "../lab";
import { Link, navigate } from "../router";
import { sourceName, StatusPill } from "./Hosts";

function HostChart({
  host,
  metric,
  range,
  title,
  color,
  format,
  yRange,
  combine = "sum",
}: {
  host: string;
  metric: string;
  range: RangeKey;
  title: string;
  color: string;
  format: (v: number) => string;
  yRange?: [number, number];
  combine?: "sum" | "max";
}) {
  const res = useSeries(metric, range, host);
  const series: ChartSeries[] = useMemo(() => combineByHost(res.data, combine).map((s) => ({ name: s.host, color, points: s.points })), [res.data, color, combine]);
  return (
    <ChartCard title={title} sub={`${range} · ${res.data ? RES_LABEL[res.data.resolution] : ""}`} error={res.error} empty={!!res.data && series.length === 0}>
      <TimeChart series={series} format={format} yRange={yRange} label={title} />
    </ChartCard>
  );
}

function NetChart({ host, range, palette }: { host: string; range: RangeKey; palette: string[] }) {
  const t = useT();
  const rx = useSeries("net_rx_bits_per_sec", range, host);
  const tx = useSeries("net_tx_bits_per_sec", range, host);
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

/** Lets the admin forget a host that stopped reporting, with its history. */
function RemoveHost({ name }: { name: string }) {
  const t = useT();
  const { status } = useAuth();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  if (!status?.authenticated) return null;
  const remove = async () => {
    setBusy(true);
    setError(null);
    try {
      await api("DELETE", `/api/v1/hosts/${encodeURIComponent(name)}`);
      navigate("/hosts");
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };
  return (
    <section id="remove-host" className="card" style={{ padding: 20, display: "flex", flexDirection: "column", gap: 12 }} aria-label={t("host.remove")}>
      {confirming ? (
        <>
          <p style={{ margin: 0 }}>{t("host.removeConfirm", { name })}</p>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => void remove()}>
              {busy ? t("host.removing") : t("host.remove")}
            </button>
            <button type="button" className="btn" onClick={() => setConfirming(false)}>
              {t("common.cancel")}
            </button>
          </div>
        </>
      ) : (
        <div>
          <button type="button" className="btn" onClick={() => setConfirming(true)}>
            {t("host.remove")}
          </button>
        </div>
      )}
      {error && <FormError message={error} />}
    </section>
  );
}

export function HostDetail({ lab, name, actions }: { lab: Lab; name: string; actions: ReactNode }) {
  const t = useT();
  const duration = useDuration();
  const host = lab.hosts?.find((h) => h.name === name);
  const color = lab.colors.get(name) ?? lab.palette[0] ?? "";
  const back = (
    <Link href="/hosts" className="crumb">
      ← {t("nav.hosts")}
    </Link>
  );

  if (lab.hosts === null) return <div className="card skeleton" style={{ height: 240 }} />;
  if (!host) {
    return (
      <>
        <PageHeader title={name} before={back} />
        <p style={{ color: "var(--text-muted)" }}>{t("host.notFound", { name })}</p>
      </>
    );
  }

  const facts: [string, string][] = [
    [t("metric.uptime"), duration(host.uptimeSeconds)],
    [t("metric.load"), decimal(host.load1)],
    [t("metric.swap"), bytesText(host.swapUsedBytes)],
    [`↓ ${t("metric.download")}`, bitrateText(host.netRxBitsPerSec)],
    [`↑ ${t("metric.upload")}`, bitrateText(host.netTxBitsPerSec)],
  ];
  if (host.tempMaxCelsius != null) facts.push([t("metric.temp"), `${Math.round(host.tempMaxCelsius)} °C`]);
  if (host.containersRunning != null) facts.push([t("metric.containers"), String(host.containersRunning)]);
  facts.push([t("host.kernel"), host.info.kernel], [t("host.arch"), host.info.arch]);
  facts.push(host.info.source ? [t("hosts.source"), sourceName(host.info.source)] : [t("host.agentVersion"), host.info.agentVersion]);

  const guests = (lab.guests ?? []).filter((g) => g.node === host.name);
  const storage = lab.storage?.find((s) => s.host === host.name);
  const agentHosts = new Set((lab.hosts ?? []).filter((h) => !h.info.source).map((h) => h.name));
  const subtitle = [`${host.info.platform} ${host.info.platformVersion}`.trim(), t("common.cores", { count: host.info.cpus }), bytesText(host.info.memTotalBytes)].filter(Boolean).join(" · ");

  return (
    <>
      <PageHeader
        title={host.name}
        subtitle={
          <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
            <span className="host-swatch" aria-hidden="true" style={{ background: color }} />
            {subtitle}
          </span>
        }
        before={back}
      >
        <StatusPill online={host.online} />
        {actions}
      </PageHeader>

      <section className="panel" style={{ display: "flex", flexDirection: "column", gap: 16 }} aria-label={t("host.details")}>
        <div style={{ display: "flex", flexDirection: "column", gap: 12, maxWidth: 560 }}>
          <Meter label={t("metric.cpu")} pct={host.noCpu ? 0 : host.cpuPercent} text={host.noCpu ? "–" : `${percent(host.cpuPercent)}%`} />
          <Meter label={t("metric.ram")} pct={host.noMem ? 0 : host.memUsedPercent} text={host.noMem ? "–" : bytesText(host.memUsedBytes)} />
        </div>
        <dl className="dl-grid">
          {facts.map(([k, v]) => (
            <div key={k}>
              <dd className="num">{v || "–"}</dd>
              <dt>{k}</dt>
            </div>
          ))}
        </dl>
      </section>

      <div className="grid-charts">
        <HostChart host={name} metric="cpu_usage_percent" range={lab.range} title={t("host.cpuHistory")} color={color} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} />
        <HostChart host={name} metric="mem_used_percent" range={lab.range} title={t("host.memHistory")} color={color} format={(v) => `${Math.round(v)}%`} yRange={[0, 100]} />
        <NetChart host={name} range={lab.range} palette={lab.palette} />
        {host.tempMaxCelsius != null && (
          <HostChart host={name} metric="temp_celsius" range={lab.range} title={t("host.tempHistory")} color={lab.palette[1] ?? color} format={(v) => `${Math.round(v)} °C`} combine="max" />
        )}
      </div>

      <TopProcesses host={name} range={lab.range} palette={lab.palette} agent={!host.info.source} />

      {(guests.length > 0 || host.info.source === "proxmox") && <GuestTable node={host.name} guests={guests} color={color} agentHosts={agentHosts} />}

      {storage && <StoragePanel storage={storage} />}

      {host.disks.length > 0 && !storage && (
        <section className="panel table-wrap" aria-labelledby="h-disks">
          <h2 id="h-disks" className="section-title" style={{ padding: "14px 0 4px" }}>
            {t("host.disks")}
          </h2>
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("host.mount")}</th>
                <th scope="col" style={{ width: "40%" }}>
                  {t("host.used")}
                </th>
                <th scope="col" className="r">
                  {t("host.size")}
                </th>
              </tr>
            </thead>
            <tbody>
              {host.disks.map((d) => (
                <tr key={d.mount}>
                  <td className="mono">{d.mount}</td>
                  <td>
                    <Meter label={d.mount} hideLabel pct={d.usedPercent} text={`${percent(d.usedPercent)}%`} />
                  </td>
                  <td className="r num">
                    {bytesText(d.usedBytes)} / {bytesText(d.totalBytes)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {!host.online && <RemoveHost name={host.name} />}
    </>
  );
}
