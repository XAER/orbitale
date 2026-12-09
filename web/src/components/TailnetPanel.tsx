import { useId, useState } from "react";
import type { Tailnet, TailnetDevice } from "../api";
import { useDuration, useT } from "../i18n";

/** Keys closer than this to expiry are flagged, as in the Tailscale admin console. */
const KEY_WARN_DAYS = 14;

function keyDays(d: TailnetDevice, now: number): number | null {
  return d.keyExpires ? Math.floor((d.keyExpires - now) / 86400) : null;
}

/** An IPv4 address first, since that is what people type. */
function mainAddress(d: TailnetDevice): string | undefined {
  return d.addresses?.find((a) => !a.includes(":")) ?? d.addresses?.[0];
}

function KeyCell({ d, now }: { d: TailnetDevice; now: number }) {
  const t = useT();
  const days = keyDays(d, now);
  if (days === null) return <span className="muted">{t("tailnet.keyNoExpiry")}</span>;
  if (days < 0)
    return (
      <span className="pill" data-state="offline">
        {t("tailnet.keyExpired")}
      </span>
    );
  if (days < KEY_WARN_DAYS)
    return (
      <span className="pill" data-state="warning">
        {t("tailnet.keyDays", { count: days })}
      </span>
    );
  return <span className="num">{t("tailnet.keyDays", { count: days })}</span>;
}

/** Tailscale on the Network page: who is online, their addresses, keys to renew and clients to update. */
export function TailnetPanel({ net, now }: { net: Tailnet; now: number }) {
  const t = useT();
  const duration = useDuration();
  const id = useId();
  const [query, setQuery] = useState("");
  const devices = net.devices ?? [];
  const online = devices.filter((d) => d.online).length;
  const expiring = devices.filter((d) => {
    const days = keyDays(d, now);
    return days !== null && days < KEY_WARN_DAYS;
  });
  const updates = devices.filter((d) => d.updateAvailable);
  const q = query.trim().toLowerCase();
  const shown = devices.filter((d) => !q || [d.name, d.fqdn, d.os, d.user, ...(d.addresses ?? []), ...(d.tags ?? [])].some((s) => s?.toLowerCase().includes(q)));
  const title = /tailscale/i.test(net.name) ? net.name : `Tailscale · ${net.name}`;

  return (
    <section className="panel tailnet" aria-labelledby={`${id}-h`}>
      <div className="proxy-head">
        <div style={{ minWidth: 0 }}>
          <h2 id={`${id}-h`} className="section-title">
            {title}
          </h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {t("tailnet.subtitle", { online, total: devices.length })}
          </span>
        </div>
        {devices.length > 8 && (
          <input
            type="search"
            className="input"
            style={{ maxWidth: 240 }}
            placeholder={t("tailnet.search")}
            aria-label={t("tailnet.searchLabel", { name: title })}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        )}
      </div>

      <dl className="dns-stats" style={{ padding: "4px 16px 12px" }}>
        <div>
          <dt>{t("tailnet.online")}</dt>
          <dd className="num">
            {online}/{devices.length}
            <small>{devices.length - online > 0 ? t("tailnet.offlineCount", { count: devices.length - online }) : t("tailnet.allOnline")}</small>
          </dd>
        </div>
        <div>
          <dt>{t("tailnet.keysExpiring", { days: KEY_WARN_DAYS })}</dt>
          <dd className="num">
            {expiring.length}
            <small>{expiring.length ? expiring.map((d) => d.name).join(", ") : t("tailnet.keysOk")}</small>
          </dd>
        </div>
        <div>
          <dt>{t("tailnet.updates")}</dt>
          <dd className="num">
            {updates.length}
            <small>{updates.length ? updates.map((d) => d.name).join(", ") : t("tailnet.updatesNone")}</small>
          </dd>
        </div>
      </dl>

      {devices.length === 0 ? (
        <p className="muted" style={{ margin: 0, padding: "0 16px 16px", fontSize: 13 }}>
          {t("tailnet.empty")}
        </p>
      ) : shown.length === 0 ? (
        <p className="muted" style={{ margin: 0, padding: "0 16px 16px", fontSize: 13 }}>
          {t("tailnet.noMatch", { query: query.trim() })}
        </p>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("tailnet.device")}</th>
                <th scope="col">{t("tailnet.status")}</th>
                <th scope="col">{t("tailnet.address")}</th>
                <th scope="col" className="hide-sm">
                  {t("tailnet.os")}
                </th>
                <th scope="col" className="hide-sm">
                  {t("tailnet.key")}
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.map((d) => {
                const addr = mainAddress(d);
                return (
                  <tr key={d.fqdn || d.name}>
                    <td>
                      <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
                        <span style={{ fontWeight: 600, display: "inline-flex", flexWrap: "wrap", alignItems: "center", gap: 6 }}>
                          {d.name}
                          {d.updateAvailable && (
                            <span className="pill" data-state="warning" title={d.clientVersion}>
                              {t("tailnet.updateAvailable")}
                            </span>
                          )}
                        </span>
                        {(d.user || d.tags?.length) && (
                          <span className="muted" style={{ fontSize: 12 }}>
                            {d.tags?.length ? d.tags.map((x) => x.replace(/^tag:/, "")).join(", ") : d.user}
                          </span>
                        )}
                      </div>
                    </td>
                    <td>
                      <span className="pill" data-state={d.online ? "online" : "offline"}>
                        {d.online ? t("tailnet.on") : t("tailnet.off")}
                      </span>
                      {!d.online && d.lastSeen ? (
                        <div className="muted" style={{ fontSize: 12, marginTop: 2 }}>
                          {t("tailnet.lastSeen", { ago: duration(Math.max(0, now - d.lastSeen)) })}
                        </div>
                      ) : null}
                    </td>
                    <td className="mono" style={{ fontSize: 13 }} title={d.addresses?.join("\n")}>
                      {addr ?? "–"}
                    </td>
                    <td className="hide-sm">{d.os || "–"}</td>
                    <td className="hide-sm">
                      <KeyCell d={d} now={now} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
