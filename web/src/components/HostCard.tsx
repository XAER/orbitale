import type { HostSnapshot } from "../api";
import { bitrateText, bytesText, decimal, percent } from "../format";
import { useDuration, useT } from "../i18n";
import { Link } from "../router";
import { CheckIcon, ServerIcon, XIcon } from "./Icons";

/** Usage at or above these percentages turns the bar to warning and critical. */
export const USAGE_WARN = 80;
export const USAGE_CRITICAL = 92;

/**
 * A labelled bar. Usage bars stay neutral until a threshold and then take the
 * status colours; progress bars (kind="progress") never do. hideLabel keeps
 * the label for screen readers only, for tables that already show it.
 */
export function Meter({ label, pct, text, hideLabel, kind = "usage" }: { label: string; pct: number; text: string; hideLabel?: boolean; kind?: "usage" | "progress" }) {
  const v = Math.min(100, Math.max(0, pct));
  const level = kind === "progress" ? "progress" : v >= USAGE_CRITICAL ? "critical" : v >= USAGE_WARN ? "warning" : "ok";
  return (
    <div className={hideLabel ? "meter meter-bare" : "meter"}>
      {!hideLabel && <span className="meter-label">{label}</span>}
      <div className="meter-track" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(v)}>
        <div className="meter-fill" data-level={level} style={{ transform: `scaleX(${v / 100})` }} />
      </div>
      <span className="meter-text num" data-level={level}>
        {text}
      </span>
    </div>
  );
}

export function HostCard({ host, color, now }: { host: HostSnapshot; color: string; now: number }) {
  const t = useT();
  const duration = useDuration();
  const root = host.disks.find((d) => d.mount === "/") ?? host.disks[0];
  const meta = [host.info.platform && `${host.info.platform} ${host.info.platformVersion}`.trim(), t("common.cores", { count: host.info.cpus }), host.info.memTotalBytes ? bytesText(host.info.memTotalBytes) : null]
    .filter(Boolean)
    .join(" · ");
  const facts: { k: string; v: string }[] = [
    { k: t("metric.uptime"), v: duration(host.uptimeSeconds) },
    { k: t("metric.load"), v: decimal(host.load1) },
    { k: `↓ ${t("metric.network")}`, v: bitrateText(host.netRxBitsPerSec) },
  ];
  if (host.tempMaxCelsius != null) facts.push({ k: t("metric.temp"), v: `${Math.round(host.tempMaxCelsius)} °C` });
  if (host.containersRunning != null) facts.push({ k: t("metric.containers"), v: String(host.containersRunning) });

  return (
    <article
      className="card"
      aria-label={host.name}
      style={{ padding: 18, display: "flex", flexDirection: "column", gap: 14, opacity: host.online ? 1 : 0.72 }}
    >
      <header style={{ display: "flex", alignItems: "center", gap: 10 }}>
        <span style={{ width: 36, height: 36, borderRadius: 10, background: "var(--surface-2)", display: "inline-flex", alignItems: "center", justifyContent: "center", color }}>
          <ServerIcon />
        </span>
        <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
          <h3 style={{ margin: 0, fontSize: 15, fontWeight: 600 }}>
            <Link href={`/hosts/${encodeURIComponent(host.name)}`} className="row-link">
              {host.name}
            </Link>
          </h3>
          <span className="num" style={{ fontSize: 11, color: "var(--text-muted)", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>
            {meta}
          </span>
        </div>
        {host.online ? (
          <span style={{ marginLeft: "auto", display: "inline-flex", alignItems: "center", gap: 6, fontSize: 12, color: "var(--status-good-ink)" }}>
            <CheckIcon size={14} />
            {t("status.online")}
          </span>
        ) : (
          <span style={{ marginLeft: "auto", display: "inline-flex", alignItems: "center", gap: 6, fontSize: 12, color: "var(--status-critical-ink)" }} title={t("status.lastSeen", { ago: duration(now - host.lastSeen) })}>
            <XIcon size={14} />
            {t("status.offline")}
          </span>
        )}
      </header>
      <Meter label={t("metric.cpu")} pct={host.noCpu ? 0 : host.cpuPercent} text={host.noCpu ? "–" : `${percent(host.cpuPercent)}%`} />
      <Meter label={t("metric.ram")} pct={host.noMem ? 0 : host.memUsedPercent} text={host.noMem ? "–" : bytesText(host.memUsedBytes)} />
      {root && <Meter label={t("metric.disk")} pct={root.usedPercent} text={bytesText(root.usedBytes)} />}
      <dl style={{ display: "flex", flexWrap: "wrap", gap: 16, margin: 0, paddingTop: 12, borderTop: "1px solid var(--border)" }}>
        {facts.map((f) => (
          <div key={f.k} style={{ display: "flex", flexDirection: "column-reverse", gap: 2 }}>
            <dd className="num" style={{ margin: 0, fontSize: 13, fontWeight: 500 }}>
              {f.v}
            </dd>
            <dt style={{ fontSize: 11, color: "var(--text-muted)" }}>{f.k}</dt>
          </div>
        ))}
      </dl>
    </article>
  );
}
