import { useMemo } from "react";
import { useSeries, type Guest, type Point } from "../api";
import { bytesText, percent } from "../format";
import { useDuration, useT, type MessageKey } from "../i18n";
import { guestHref, Link } from "../router";
import { BoxIcon, ServerIcon } from "./Icons";
import { sparkPath } from "./KpiTile";

/** "running" / "stopped" / "paused", with a fallback for other states. */
export function GuestStatus({ status }: { status: string }) {
  const t = useT();
  const known = ["running", "stopped", "paused"].includes(status);
  const state = status === "running" ? "online" : status === "stopped" ? "stopped" : "warning";
  return (
    <span className="pill" data-state={state}>
      <span aria-hidden="true" className="pill-dot" />
      {known ? t(`guests.state.${status}` as MessageKey) : status}
    </span>
  );
}

export function GuestKind({ kind }: { kind: string }) {
  const t = useT();
  return (
    <span style={{ display: "inline-flex", alignItems: "center", gap: 6, color: "var(--text-secondary)" }}>
      {kind === "lxc" ? <BoxIcon size={14} /> : <ServerIcon size={14} />}
      {kind === "lxc" ? t("guests.kind.lxc") : kind === "vm" ? t("guests.kind.vm") : kind}
    </span>
  );
}

function Spark({ points, color, label }: { points: Point[]; color: string; label: string }) {
  const p = sparkPath(points, 96, 24);
  return (
    <svg viewBox="0 0 96 28" width="96" height="28" role="img" aria-label={label} style={{ display: "block" }}>
      {p && <path d={p.line} vectorEffect="non-scaling-stroke" style={{ fill: "none", stroke: color, strokeWidth: 1.5, strokeLinejoin: "round" }} />}
    </svg>
  );
}

const pct = (used: number, total: number) => (total > 0 ? (used / total) * 100 : 0);

/** VMs and containers of one node, with a CPU sparkline of the last hour. */
export function GuestTable({ node, guests, color, agentHosts }: { node: string; guests: Guest[]; color: string; agentHosts: Set<string> }) {
  const t = useT();
  const duration = useDuration();
  // One request for every guest of the node: series come back per guest label.
  const cpu = useSeries("guest_cpu_usage_percent", "1h", node);
  const sparks = useMemo(() => {
    const m = new Map<string, Point[]>();
    for (const s of cpu.data?.series ?? []) if (s.labels?.guest) m.set(s.labels.guest, s.points ?? []);
    return m;
  }, [cpu.data]);
  const running = guests.filter((g) => g.status === "running").length;

  return (
    <section className="card table-wrap" aria-labelledby="h-guests">
      <div style={{ display: "flex", alignItems: "baseline", gap: 10, padding: "16px 16px 4px" }}>
        <h2 id="h-guests" className="section-title">
          {t("guests.title")}
        </h2>
        <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{t("guests.running", { running, count: guests.length })}</span>
      </div>
      {guests.length === 0 ? (
        <p style={{ padding: "8px 16px 16px", margin: 0, color: "var(--text-muted)" }}>{t("guests.none")}</p>
      ) : (
        <table className="table">
          <thead>
            <tr>
              <th scope="col">{t("guests.name")}</th>
              <th scope="col">{t("guests.type")}</th>
              <th scope="col">{t("hosts.status")}</th>
              <th scope="col" className="r">
                {t("metric.cpu")}
              </th>
              <th scope="col">
                <span className="visually-hidden">{t("guests.cpuLastHour")}</span>
              </th>
              <th scope="col" className="r">
                {t("metric.ram")}
              </th>
              <th scope="col" className="r">
                {t("metric.disk")}
              </th>
              <th scope="col" className="r">
                {t("metric.uptime")}
              </th>
            </tr>
          </thead>
          <tbody>
            {guests.map((g) => {
              const on = g.status === "running";
              return (
                <tr key={g.id} style={{ opacity: on ? 1 : 0.7 }}>
                  <th scope="row" style={{ textAlign: "left", fontWeight: 400, padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
                    <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
                      <span className="num" style={{ color: "var(--text-muted)", fontSize: 12, minWidth: 32 }}>
                        {g.nativeId}
                      </span>
                      <Link href={guestHref(g.id)} className="row-link">
                        {g.name}
                      </Link>
                      {agentHosts.has(g.name) && <span className="badge">{t("guests.agentBadge")}</span>}
                    </span>
                  </th>
                  <td>
                    <GuestKind kind={g.kind} />
                  </td>
                  <td>
                    <GuestStatus status={g.status} />
                  </td>
                  <td className="r num">{on ? `${percent(g.cpuPercent)}%` : "–"}</td>
                  <td>{on && <Spark points={sparks.get(g.id) ?? []} color={color} label={t("guests.cpuSparkLabel", { name: g.name })} />}</td>
                  <td className="r num">
                    {on ? `${percent(pct(g.memUsedBytes, g.memTotalBytes))}%` : "–"} <span style={{ color: "var(--text-muted)" }}>· {bytesText(g.memTotalBytes)}</span>
                  </td>
                  <td className="r num">{g.diskUsedBytes > 0 ? `${percent(pct(g.diskUsedBytes, g.diskTotalBytes))}%` : g.diskTotalBytes ? bytesText(g.diskTotalBytes) : "–"}</td>
                  <td className="r num">{on ? duration(g.uptimeSeconds) : "–"}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}
