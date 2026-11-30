import { useId, type CSSProperties } from "react";
import type { DNSStats, TopEntry } from "../api";
import { decimal, formatLocale } from "../format";
import { useT } from "../i18n";

const count = (v: number) => decimal(v, 0);

function share(part: number, total: number): string {
  if (total <= 0) return "0";
  const p = (part / total) * 100;
  return decimal(p, p < 10 ? 1 : 0);
}

/** Hour labels for the bars, oldest first, in the viewer's locale. */
function hourLabel(updated: number, back: number): string {
  const d = new Date((updated - back * 3600) * 1000);
  return d.toLocaleTimeString(formatLocale(), { hour: "2-digit", minute: "2-digit" }).replace(/:\d\d/, ":00");
}

function HourlyBars({ dns, colors }: { dns: DNSStats; colors: [string, string] }) {
  const t = useT();
  const q = dns.hourlyQueries ?? [];
  const b = dns.hourlyBlocked ?? [];
  if (q.length < 2) return null;
  const max = Math.max(...q, 1);
  const w = 100 / q.length;
  const last = q.length - 1;
  return (
    <figure style={{ margin: 0, display: "flex", flexDirection: "column", gap: 8 }}>
      <figcaption style={{ display: "flex", flexWrap: "wrap", alignItems: "baseline", justifyContent: "space-between", gap: 8 }}>
        <span style={{ fontSize: 13, fontWeight: 600 }}>{t("dns.hourly")}</span>
        <span className="legend">
          <span>
            <i style={{ background: colors[0] }} aria-hidden="true" />
            {t("dns.legendQueries")}
          </span>
          <span>
            <i style={{ background: colors[1] }} aria-hidden="true" />
            {t("dns.legendBlocked")}
          </span>
        </span>
      </figcaption>
      <svg viewBox="0 0 100 40" preserveAspectRatio="none" width="100%" height="120" role="img" aria-label={t("dns.hourlyLabel")} style={{ display: "block" }}>
        {q.map((v, i) => {
          const h = (v / max) * 40;
          const hb = ((b[i] ?? 0) / max) * 40;
          return (
            <g key={i}>
              <title>{`${hourLabel(dns.updated, last - i)} · ${t("dns.legendQueries")} ${count(v)} · ${t("dns.legendBlocked")} ${count(b[i] ?? 0)}`}</title>
              <rect x={i * w + w * 0.12} y={40 - h} width={w * 0.76} height={h} rx={0.4} style={{ fill: colors[0], opacity: 0.35 }} />
              <rect x={i * w + w * 0.12} y={40 - hb} width={w * 0.76} height={hb} rx={0.4} style={{ fill: colors[1] }} />
            </g>
          );
        })}
      </svg>
      <div className="num" aria-hidden="true" style={{ display: "flex", justifyContent: "space-between", fontSize: 11, color: "var(--text-muted)" }}>
        <span>{hourLabel(dns.updated, last)}</span>
        <span>{hourLabel(dns.updated, Math.round(last / 2))}</span>
        <span>{hourLabel(dns.updated, 0)}</span>
      </div>
    </figure>
  );
}

function TopList({ title, items, color }: { title: string; items: TopEntry[]; color: string }) {
  const t = useT();
  const id = useId();
  const max = Math.max(...items.map((i) => i.count), 1);
  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 8, minWidth: 0 }}>
      <h3 id={id} style={{ margin: 0, fontSize: 13, fontWeight: 600 }}>
        {title}
      </h3>
      {items.length === 0 ? (
        <p className="muted" style={{ margin: 0, fontSize: 13 }}>
          {t("dns.none")}
        </p>
      ) : (
        <ol className="top-list" aria-labelledby={id}>
          {items.slice(0, 6).map((e) => (
            <li key={e.name} style={{ "--bar": `${(e.count / max) * 100}%`, "--bar-color": color } as CSSProperties}>
              <span className="top-name" title={e.name}>
                {e.name}
              </span>
              <span className="num">{count(e.count)}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

/** AdGuard Home or Pi-hole: totals, hourly bars and rankings. */
export function DNSPanel({ dns, palette }: { dns: DNSStats; palette: string[] }) {
  const t = useT();
  const id = useId();
  const queriesColor = palette[0] ?? "currentColor";
  const blockedColor = palette[5] ?? palette[1] ?? "currentColor";
  const period = dns.periodHours >= 48 && dns.periodHours % 24 === 0 ? t("dns.periodDays", { count: dns.periodHours / 24 }) : t("dns.period", { count: dns.periodHours });
  return (
    <section className="card" aria-labelledby={id} style={{ padding: 20, display: "flex", flexDirection: "column", gap: 18, minWidth: 0 }}>
      <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
        <h2 id={id} style={{ margin: 0, fontSize: 16, fontWeight: 600 }}>
          {t("dns.title")}
        </h2>
        <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{t("dns.subtitle", { name: dns.name || (dns.source === "pihole" ? "Pi-hole" : "AdGuard Home") })}</span>
      </div>
      <dl className="dns-stats">
        <div>
          <dt>{t("dns.queries")}</dt>
          <dd className="num">{count(dns.queries)}</dd>
        </div>
        <div>
          <dt>{t("dns.blocked")}</dt>
          <dd className="num">
            {count(dns.blocked)}
            <small>{t("dns.blockedShare", { share: share(dns.blocked, dns.queries) })}</small>
          </dd>
        </div>
        <div>
          <dt>{t("dns.avgTime")}</dt>
          <dd className="num">{decimal(dns.avgMs, dns.avgMs < 10 ? 1 : 0)} ms</dd>
        </div>
        <div>
          <dt>{t("dns.protection")}</dt>
          <dd>
            <span className="pill" data-state={dns.protection ? "online" : "warning"}>
              <span aria-hidden="true" className="pill-dot" />
              {dns.protection ? t("dns.protectionOn") : t("dns.protectionOff")}
            </span>
          </dd>
        </div>
      </dl>
      <HourlyBars dns={dns} colors={[queriesColor, blockedColor]} />
      <div className="grid-top">
        <TopList title={t("dns.topBlocked")} items={dns.topBlocked} color={blockedColor} />
        <TopList title={t("dns.topClients")} items={dns.topClients} color={queriesColor} />
        <TopList title={t("dns.topQueried")} items={dns.topQueried} color={queriesColor} />
      </div>
      <p className="muted" style={{ margin: 0, fontSize: 12 }}>
        {t("dns.topPeriod", { period })}
      </p>
    </section>
  );
}
