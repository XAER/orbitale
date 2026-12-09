import { useId, useMemo, useState } from "react";
import type { Proxy, ProxyCert, ProxyRoute } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Link } from "../router";
import { ExternalIcon } from "./Icons";

/** Certificates closer than this to expiry are flagged (same as monitors). */
const CERT_WARN_DAYS = 14;

/** Days left on a certificate, or null when unknown. */
export function certDaysLeft(c: ProxyCert | undefined, now: number): number | null {
  if (!c?.notAfter) return null;
  return Math.floor((c.notAfter - now) / 86400);
}

/** A certificate that needs attention: not valid, expired or close to it. */
export function certNeedsCare(c: ProxyCert | undefined, now: number): boolean {
  if (!c) return false;
  if (c.valid === false && c.reason !== "untrusted") return true;
  const d = certDaysLeft(c, now);
  return d !== null && d < CERT_WARN_DAYS;
}

/** Routes with a problem: an error, a backend down or a certificate to renew. */
export function routeHasIssue(r: ProxyRoute, now: number): boolean {
  if (r.status === "disabled") return false;
  return r.status === "error" || (r.upstreams ?? []).some((u) => u.status === "down") || (r.tls && certNeedsCare(r.cert, now));
}

/** Host names a browser can open (no wildcards or patterns). */
function openable(host: string): boolean {
  return /^[a-z0-9.-]+(:\d+)?$/i.test(host) && host.includes(".");
}

function siteURL(r: ProxyRoute, host: string): string {
  const path = (r.path ?? "").replace(/\*.*$/, "");
  return `${r.tls ? "https" : "http"}://${host}${path}`;
}

function CertBadge({ r, now }: { r: ProxyRoute; now: number }) {
  const t = useT();
  if (!r.tls) return <span className="muted">{t("services.proxy.noTLS")}</span>;
  const c = r.cert;
  if (!c) return <span className="muted">–</span>;
  const days = certDaysLeft(c, now);
  const title = [c.name, c.issuer && t("services.proxy.issuer", { issuer: c.issuer }), c.error].filter(Boolean).join(" · ");
  if (days === null && c.error)
    return (
      <span className="pill" data-state="warning" title={c.error}>
        {t("services.proxy.certUnreachable")}
      </span>
    );
  if (days !== null && days <= 0)
    return (
      <span className="pill" data-state="offline" title={title}>
        {t("services.certExpired")}
      </span>
    );
  if (c.valid === false && c.reason !== "untrusted")
    return (
      <span className="pill" data-state="offline" title={title}>
        {t("services.certInvalid")}
      </span>
    );
  const warn = days !== null && days < CERT_WARN_DAYS;
  return (
    <span className="proxy-cert" title={title}>
      {days === null ? (
        <span className="muted">–</span>
      ) : (
        <span className={warn ? "pill" : "num muted"} data-state={warn ? "warning" : undefined}>
          {t("services.certDays", { count: days })}
        </span>
      )}
      {c.reason === "untrusted" && (
        <Link href="/settings#trusted-cas" className="proxy-cert-note">
          {t("services.proxy.untrusted")}
        </Link>
      )}
    </span>
  );
}

function RouteStatus({ r }: { r: ProxyRoute }) {
  const t = useT();
  const down = (r.upstreams ?? []).filter((u) => u.status === "down").length;
  const state = r.status === "disabled" ? "stopped" : r.status === "error" || down > 0 ? "offline" : "online";
  const text = r.status === "enabled" && down > 0 ? t("services.proxy.backendDown") : t(`services.proxy.status.${r.status}` as MessageKey);
  return (
    <span className="pill" data-state={state} title={r.problem || undefined}>
      <span aria-hidden="true" className="pill-dot" />
      {text}
    </span>
  );
}

function Destination({ r }: { r: ProxyRoute }) {
  const t = useT();
  if (r.kind === "redirect")
    return (
      <span className="mono proxy-dest">
        <span aria-hidden="true">→ </span>
        <span className="visually-hidden">{t("services.proxy.redirectTo")} </span>
        {r.target || "–"}
      </span>
    );
  if (r.kind === "files") return <span className="muted">{t("services.proxy.files")}</span>;
  const ups = r.upstreams ?? [];
  if (ups.length === 0) return <span className="mono muted">{r.target || "–"}</span>;
  return (
    <ul className="proxy-ups">
      {ups.map((u) => (
        <li key={u.address} className="mono" data-state={u.status}>
          {u.status && <span aria-hidden="true" className="proxy-dot" />}
          <span title={u.address}>{u.address.replace(/^https?:\/\//, "")}</span>
          {u.status && <span className="visually-hidden"> ({t(`services.proxy.upstream.${u.status}` as MessageKey)})</span>}
        </li>
      ))}
    </ul>
  );
}

function Site({ r }: { r: ProxyRoute }) {
  const t = useT();
  const [main, ...rest] = r.hosts;
  if (!main) return <span className="muted">{r.path ? r.path : t("services.proxy.anyHost")}</span>;
  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
      {openable(main) ? (
        <a href={siteURL(r, main)} target="_blank" rel="noopener noreferrer" className="proxy-site" aria-label={`${t("services.open", { name: main })} ${t("links.newTab")}`}>
          {main}
          {r.path && <span className="muted">{r.path}</span>}
          <ExternalIcon size={12} />
        </a>
      ) : (
        <span className="proxy-site">
          {main}
          {r.path && <span className="muted">{r.path}</span>}
        </span>
      )}
      {rest.length > 0 && (
        <span className="muted" style={{ fontSize: 12 }} title={rest.join(", ")}>
          {rest.length === 1 ? rest[0] : t("services.proxy.moreHosts", { count: rest.length })}
        </span>
      )}
      {r.problem && <span className="proxy-problem">{r.problem}</span>}
    </div>
  );
}

/** The routes of one reverse proxy, with search and the shared problems filter. */
export function ProxyPanel({ proxy, now, issuesOnly }: { proxy: Proxy; now: number; issuesOnly: boolean }) {
  const t = useT();
  const id = useId();
  const [query, setQuery] = useState("");
  const routes = proxy.routes ?? [];
  const issues = useMemo(() => routes.filter((r) => routeHasIssue(r, now)), [routes, now]);
  const q = query.trim().toLowerCase();
  const shown = (issuesOnly ? issues : routes).filter(
    (r) => !q || r.hosts.some((h) => h.includes(q)) || (r.upstreams ?? []).some((u) => u.address.toLowerCase().includes(q)) || (r.target ?? "").toLowerCase().includes(q),
  );
  const showProvider = routes.some((r) => r.provider);
  const meta = [proxy.version ? `${proxy.app} ${proxy.version}` : proxy.app !== proxy.name ? proxy.app : "", t("services.proxy.routes", { count: routes.length })].filter(Boolean).join(" · ");

  return (
    <section className="panel table-wrap" aria-labelledby={`${id}-h`}>
      <div className="proxy-head">
        <div style={{ minWidth: 0 }}>
          <h2 id={`${id}-h`} className="section-title">
            {proxy.name || proxy.app}
          </h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {meta}
            {issues.length > 0 && (
              <>
                {" · "}
                <span className="proxy-issues">{t("services.proxy.issues", { count: issues.length })}</span>
              </>
            )}
          </span>
        </div>
        {routes.length > 8 && (
          <input
            type="search"
            className="input"
            style={{ maxWidth: 240 }}
            placeholder={t("services.proxy.search")}
            aria-label={t("services.proxy.searchLabel", { name: proxy.name || proxy.app })}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        )}
      </div>
      {shown.length === 0 ? (
        <p style={{ padding: "8px 16px 16px", margin: 0, color: "var(--text-muted)" }}>
          {routes.length === 0 ? t("services.proxy.empty") : q ? t("services.proxy.noMatch", { query }) : t("services.proxy.noIssues")}
        </p>
      ) : (
        <table className="table proxy-table">
          <thead>
            <tr>
              <th scope="col">{t("services.proxy.site")}</th>
              <th scope="col" className="hide-sm">
                {t("services.proxy.destination")}
              </th>
              <th scope="col" className="hide-sm">
                {t("services.status")}
              </th>
              {showProvider && (
                <th scope="col" className="hide-sm">
                  {t("services.proxy.provider")}
                </th>
              )}
              <th scope="col">{t("services.cert")}</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((r) => (
              <tr key={r.id} data-disabled={r.status === "disabled" || undefined}>
                <td>
                  <Site r={r} />
                  <div className="proxy-dest-sm">
                    <Destination r={r} />
                    <RouteStatus r={r} />
                  </div>
                </td>
                <td className="hide-sm">
                  <Destination r={r} />
                </td>
                <td className="hide-sm">
                  <RouteStatus r={r} />
                </td>
                {showProvider && (
                  <td className="hide-sm">
                    <span className="muted" style={{ fontSize: 12 }}>
                      {r.provider || "–"}
                    </span>
                  </td>
                )}
                <td>
                  <CertBadge r={r} now={now} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
