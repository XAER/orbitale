import type { ReactNode } from "react";
import { HostCard } from "../components/HostCard";
import { CheckIcon, XIcon } from "../components/Icons";
import { PageHeader } from "../components/Page";
import { bitrateText, bytesText, percent } from "../format";
import { useDuration, useT } from "../i18n";
import type { Lab } from "../lab";
import { Link } from "../router";

export function StatusPill({ online }: { online: boolean }) {
  const t = useT();
  return (
    <span className="pill" data-state={online ? "online" : "offline"}>
      {online ? <CheckIcon size={14} /> : <XIcon size={14} />}
      {online ? t("status.online") : t("status.offline")}
    </span>
  );
}

/** Display name of the integration that reports a host. */
export function sourceName(source: string): string {
  const names: Record<string, string> = { proxmox: "Proxmox VE", synology: "Synology DSM", truenas: "TrueNAS", unraid: "Unraid" };
  return names[source] ?? source;
}

export function Hosts({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  const duration = useDuration();
  const list = lab.hosts ?? [];
  const loading = lab.hosts === null;

  return (
    <>
      <PageHeader title={t("hosts.title")} subtitle={t("hosts.subtitle", { count: list.length })}>
        {actions}
      </PageHeader>
      {loading ? (
        <div className="card skeleton" style={{ height: 160 }} />
      ) : list.length === 0 ? (
        <p style={{ color: "var(--text-muted)" }}>{t("overview.emptyHint")}</p>
      ) : (
        <>
          <section className="panel table-wrap" aria-label={t("hosts.tableLabel")}>
            <table className="table">
              <thead>
                <tr>
                  <th scope="col">{t("hosts.name")}</th>
                  <th scope="col">{t("hosts.status")}</th>
                  <th scope="col">{t("hosts.system")}</th>
                  <th scope="col">{t("hosts.source")}</th>
                  <th scope="col" className="r">
                    {t("metric.cpu")}
                  </th>
                  <th scope="col" className="r">
                    {t("metric.ram")}
                  </th>
                  <th scope="col" className="r">
                    {t("hosts.rootDisk")}
                  </th>
                  <th scope="col" className="r">
                    ↓ {t("metric.network")}
                  </th>
                  <th scope="col" className="r">
                    {t("metric.temp")}
                  </th>
                  <th scope="col" className="r">
                    {t("metric.uptime")}
                  </th>
                </tr>
              </thead>
              <tbody>
                {list.map((h) => {
                  const root = h.disks.find((d) => d.mount === "/") ?? h.disks[0];
                  return (
                    <tr key={h.name}>
                      <th scope="row" style={{ textAlign: "left", fontWeight: 400, padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
                        <span style={{ display: "inline-flex", alignItems: "center", gap: 10 }}>
                          <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: 2, background: lab.colors.get(h.name) }} />
                          <Link href={`/hosts/${encodeURIComponent(h.name)}`} className="row-link">
                            {h.name}
                          </Link>
                        </span>
                      </th>
                      <td>
                        <StatusPill online={h.online} />
                      </td>
                      <td style={{ color: "var(--text-secondary)" }}>
                        {[h.info.platform, h.info.platformVersion].filter(Boolean).join(" ")} · {t("common.cores", { count: h.info.cpus })}
                      </td>
                      <td style={{ color: "var(--text-secondary)" }}>{h.info.source ? sourceName(h.info.source) : t("hosts.sourceAgent")}</td>
                      <td className="r num">{h.noCpu ? "–" : `${percent(h.cpuPercent)}%`}</td>
                      <td className="r num">
                        {h.noMem ? (
                          "–"
                        ) : (
                          <>
                            {percent(h.memUsedPercent)}% <span style={{ color: "var(--text-muted)" }}>· {bytesText(h.memUsedBytes)}</span>
                          </>
                        )}
                      </td>
                      <td className="r num" style={{ color: root && root.usedPercent >= 85 ? "var(--status-warning-ink)" : undefined }}>
                        {root ? `${percent(root.usedPercent)}%` : "–"}
                      </td>
                      <td className="r num">{bitrateText(h.netRxBitsPerSec)}</td>
                      <td className="r num">{h.tempMaxCelsius != null ? `${Math.round(h.tempMaxCelsius)} °C` : "–"}</td>
                      <td className="r num">{duration(h.uptimeSeconds)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </section>
          <div className="grid-hosts">
            {list.map((h) => (
              <HostCard key={h.name} host={h} color={lab.colors.get(h.name) ?? ""} now={lab.now} />
            ))}
          </div>
        </>
      )}
    </>
  );
}
