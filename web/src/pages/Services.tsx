import { useMemo, useState, type ReactNode } from "react";
import { useSeries, type Monitor, type Point, type Proxy, type ProxyRoute, type SeriesResponse } from "../api";
import { CheckCircleIcon, ExternalIcon } from "../components/Icons";
import { KpiTile } from "../components/KpiTile";
import { certDaysLeft, certNeedsCare, routeHasIssue } from "../components/ProxyPanel";
import { PageHeader } from "../components/Page";
import { Segmented } from "../components/Segmented";
import { Spark } from "../components/Spark";
import { decimal, percent } from "../format";
import { useT, type MessageKey } from "../i18n";
import type { Lab } from "../lab";
import { Link } from "../router";

/** Series of monitors are stored under this pseudo-host on the server. */
export const MONITOR_HOST = "@monitors";
/** Certificates closer than this to expiry are flagged. */
export const CERT_WARN_DAYS = 14;

/** What is wrong with a route, in a few words. */
function routeProblem(r: ProxyRoute, now: number, t: ReturnType<typeof useT>): string {
  if (r.status === "error") return t("services.proxy.status.error");
  if ((r.upstreams ?? []).some((u) => u.status === "down")) return t("services.proxy.backendDown");
  const days = certDaysLeft(r.cert, now);
  if (days !== null && days <= 0) return t("services.certExpired");
  if (r.cert?.valid === false) return t("services.certInvalid");
  return days !== null ? `${t("services.cert")} · ${t("services.certDays", { count: days })}` : t("services.certInvalid");
}

/**
 * Reverse proxies live on the Network page; here only the sites that need
 * attention, next to the monitors, with a way to the full list.
 */
function ProxySummary({ proxies, now }: { proxies: Proxy[]; now: number }) {
  const t = useT();
  const rows = proxies.flatMap((p) => (p.routes ?? []).filter((r) => routeHasIssue(r, now)).map((r) => ({ p, r })));
  const total = proxies.reduce((n, p) => n + (p.routes ?? []).filter((r) => r.status !== "disabled").length, 0);
  return (
    <section className="card table-wrap" aria-labelledby="h-proxy-summary">
      <div style={{ display: "flex", flexWrap: "wrap", alignItems: "baseline", justifyContent: "space-between", gap: 8, padding: "16px 16px 4px" }}>
        <h2 id="h-proxy-summary" className="section-title">
          {t("services.proxySummary.title")}
        </h2>
        <Link href="/network#net-proxy" className="target-link">
          {t("services.proxySummary.all", { count: total })}
        </Link>
      </div>
      {rows.length === 0 ? (
        <p style={{ padding: "4px 16px 16px", margin: 0, color: "var(--text-muted)" }}>{t("services.proxySummary.ok", { count: total })}</p>
      ) : (
        <table className="table">
          <thead>
            <tr>
              <th scope="col">{t("services.proxy.site")}</th>
              <th scope="col">{t("services.proxySummary.problem")}</th>
              <th scope="col" className="hide-sm">
                {t("services.proxySummary.proxy")}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map(({ p, r }) => (
              <tr key={`${p.instance}/${r.id}`}>
                <td style={{ fontWeight: 600, overflowWrap: "anywhere" }}>{r.hosts[0] ?? t("services.proxy.anyHost")}</td>
                <td>
                  <span className="pill" data-state="offline">
                    {routeProblem(r, now, t)}
                  </span>
                </td>
                <td className="hide-sm muted">{p.name || p.app}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}

const ORDER: Record<string, number> = { down: 0, pending: 1, maintenance: 2, up: 3 };

export function sortMonitors(list: Monitor[]): Monitor[] {
  return [...list].sort((a, b) => (ORDER[a.status] ?? 1) - (ORDER[b.status] ?? 1) || a.name.localeCompare(b.name));
}

function byMonitor(res: SeriesResponse | null): Map<string, Point[]> {
  const m = new Map<string, Point[]>();
  for (const s of res?.series ?? []) if (s.labels?.monitor) m.set(s.labels.monitor, s.points ?? []);
  return m;
}

/** Share of up checks in the range, 0–100, or null without data. */
export function uptimeOf(points: Point[] | undefined): number | null {
  if (!points || points.length === 0) return null;
  return (points.reduce((a, p) => a + p.v, 0) / points.length) * 100;
}

/** 100% only when every check was up: lower values never round up to it. */
export function uptimeText(v: number): string {
  if (v >= 100) return "100%";
  const digits = v >= 99 ? 2 : 1;
  const f = 10 ** digits;
  return `${decimal(Math.floor(v * f) / f, digits)}%`;
}

function isWebURL(s: string): boolean {
  return /^https?:\/\//i.test(s);
}

export function MonitorStatus({ status }: { status: string }) {
  const t = useT();
  const state = status === "up" ? "online" : status === "down" ? "offline" : status === "maintenance" ? "stopped" : "warning";
  const known = status in ORDER;
  return (
    <span className="pill" data-state={state}>
      <span aria-hidden="true" className="pill-dot" />
      {known ? t(`services.state.${status}` as MessageKey) : status}
    </span>
  );
}

function CertCell({ m }: { m: Monitor }) {
  const t = useT();
  if (m.certDays === undefined && m.certValid === undefined) return <span className="muted">–</span>;
  if (m.certValid === false)
    return (
      <span className="pill" data-state="offline">
        {t("services.certInvalid")}
      </span>
    );
  const days = Math.floor(m.certDays ?? 0);
  if (days <= 0)
    return (
      <span className="pill" data-state="offline">
        {t("services.certExpired")}
      </span>
    );
  return (
    <span className={days < CERT_WARN_DAYS ? "pill" : "num muted"} data-state={days < CERT_WARN_DAYS ? "warning" : undefined}>
      {t("services.certDays", { count: days })}
    </span>
  );
}

export function ServicesEmpty({ title, body, cta, icon }: { title: string; body: string; cta: string; icon: ReactNode }) {
  return (
    <section className="card" style={{ padding: 28, display: "flex", flexDirection: "column", alignItems: "flex-start", gap: 14, maxWidth: 640 }}>
      <span style={{ color: "var(--accent)", display: "inline-flex" }}>{icon}</span>
      <h2 style={{ margin: 0, fontSize: 18 }}>{title}</h2>
      <p className="muted" style={{ margin: 0 }}>
        {body}
      </p>
      <Link href="/integrations" className="btn btn-primary">
        {cta}
      </Link>
    </section>
  );
}

export function Services({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  const [filter, setFilter] = useState<"all" | "issues">("all");
  const up = useSeries("monitor_up", lab.range, MONITOR_HOST);
  const resp = useSeries("monitor_response_ms", lab.range, MONITOR_HOST);
  const upBy = useMemo(() => byMonitor(up.data), [up.data]);
  const respBy = useMemo(() => byMonitor(resp.data), [resp.data]);

  const all = useMemo(() => sortMonitors(lab.monitors ?? []), [lab.monitors]);
  const proxies = lab.proxies ?? [];
  const routes = proxies.flatMap((p) => p.routes ?? []);
  const loading = lab.monitors === null || lab.proxies === null;
  const shown = filter === "issues" ? all.filter((m) => m.status !== "up") : all;
  const upCount = all.filter((m) => m.status === "up").length;
  const downCount = all.filter((m) => m.status === "down").length;
  const times = all.filter((m) => m.status === "up" && m.responseMs !== undefined).map((m) => m.responseMs!);
  const avg = times.length ? times.reduce((a, v) => a + v, 0) / times.length : null;
  const expiring = [
    ...all.filter((m) => m.certValid === false || (m.certDays !== undefined && m.certDays < CERT_WARN_DAYS)).map((m) => m.name),
    ...routes.filter((r) => r.tls && r.status !== "disabled" && certNeedsCare(r.cert, lab.now)).map((r) => r.hosts[0] ?? r.id),
  ];
  const expiringNames = [...new Set(expiring)];
  const routeIssues = routes.filter((r) => routeHasIssue(r, lab.now));
  const color = lab.palette[0] ?? "currentColor";

  if (!loading && all.length === 0 && proxies.length === 0) {
    return (
      <>
        <PageHeader title={t("services.title")} />
        <ServicesEmpty title={t("services.emptyTitle")} body={t("services.emptyBody")} cta={t("services.connect")} icon={<CheckCircleIcon size={28} />} />
      </>
    );
  }

  const subtitle = loading
    ? undefined
    : [all.length ? t("services.subtitle", { count: all.length }) : "", routes.length ? t("services.proxy.routes", { count: routes.length }) : ""].filter(Boolean).join(" · ");
  const filterControl = (
    <Segmented
      label={t("services.filter")}
      value={filter}
      onChange={setFilter}
      options={[
        { value: "all", label: t("services.filterAll") },
        { value: "issues", label: t("services.filterIssues") },
      ]}
    />
  );

  return (
    <>
      <PageHeader title={t("services.title")} subtitle={subtitle}>
        {actions}
      </PageHeader>
      <section aria-label="KPI" className="grid-kpi">
        {all.length > 0 || loading ? (
          <>
            <KpiTile label={t("services.up")} value={`${upCount}/${all.length}`} color={lab.palette[3] ?? ""} loading={loading} />
            <KpiTile
              label={t("services.down")}
              value={String(downCount)}
              sub={
                downCount
                  ? all
                      .filter((m) => m.status === "down")
                      .map((m) => m.name)
                      .join(", ")
                  : t("services.noIssues")
              }
              color={lab.palette[5] ?? ""}
              loading={loading}
            />
            <KpiTile label={t("services.avgResponse")} value={avg === null ? "–" : percent(avg)} unit={avg === null ? undefined : "ms"} color={color} loading={loading} />
          </>
        ) : (
          <>
            <KpiTile label={t("services.proxy.kpiRoutes")} value={String(routes.filter((r) => r.status !== "disabled").length)} sub={t("services.proxy.kpiProxies", { count: proxies.length })} color={lab.palette[3] ?? ""} />
            <KpiTile
              label={t("services.proxy.kpiIssues")}
              value={String(routeIssues.length)}
              sub={routeIssues.length ? routeIssues.map((r) => r.hosts[0] ?? r.id).join(", ") : t("services.proxy.noIssues")}
              color={lab.palette[5] ?? ""}
            />
          </>
        )}
        <KpiTile
          label={t("services.certsExpiring")}
          value={String(expiringNames.length)}
          sub={expiringNames.length ? expiringNames.join(", ") : t("services.certsOk", { days: CERT_WARN_DAYS })}
          color={lab.palette[2] ?? ""}
          loading={loading}
        />
      </section>

      {(all.length > 0 || loading) && (
      <section className="card table-wrap" aria-labelledby="h-monitors">
        <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 12, padding: "16px 16px 4px" }}>
          <h2 id="h-monitors" className="section-title">
            {t("services.name")}
          </h2>
          {filterControl}
        </div>
        {loading ? (
          <div className="skeleton" style={{ height: 160, margin: 16 }} />
        ) : shown.length === 0 ? (
          <p style={{ padding: "8px 16px 16px", margin: 0, color: "var(--text-muted)" }}>{t("services.noIssues")}</p>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("services.name")}</th>
                <th scope="col" className="hide-sm">
                  {t("services.type")}
                </th>
                <th scope="col">{t("services.status")}</th>
                <th scope="col" className="r">
                  {t("services.response")}
                </th>
                <th scope="col" className="hide-sm">
                  <span className="visually-hidden">{t("services.responseHistory")}</span>
                </th>
                <th scope="col" className="r">
                  <abbr title={t("services.uptimeHelp")} style={{ textDecoration: "none" }}>
                    {t("services.uptime")} · {lab.range}
                  </abbr>
                </th>
                <th scope="col">{t("services.cert")}</th>
              </tr>
            </thead>
            <tbody>
              {shown.map((m) => {
                const uptime = uptimeOf(upBy.get(m.id));
                return (
                  <tr key={m.id}>
                    <td>
                      <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
                        <span style={{ fontWeight: 600 }}>{m.name}</span>
                        {m.target &&
                          (isWebURL(m.target) ? (
                            <a
                              href={m.target}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="mono target-link"
                              aria-label={`${t("services.open", { name: m.name })} ${t("links.newTab")}`}
                            >
                              {m.target}
                              <ExternalIcon size={12} />
                            </a>
                          ) : (
                            <span className="mono" style={{ fontSize: 12, color: "var(--text-muted)" }}>
                              {m.target}
                            </span>
                          ))}
                      </div>
                    </td>
                    <td className="hide-sm">
                      <span className="muted" style={{ textTransform: "uppercase", fontSize: 11, letterSpacing: ".04em" }}>
                        {m.type || "–"}
                      </span>
                    </td>
                    <td>
                      <MonitorStatus status={m.status} />
                    </td>
                    <td className="r num">{m.status === "up" && m.responseMs !== undefined ? `${percent(m.responseMs)} ms` : "–"}</td>
                    <td className="hide-sm">
                      <Spark points={respBy.get(m.id) ?? []} color={color} label={t("services.responseSpark", { name: m.name })} />
                    </td>
                    <td className="r num">{uptime === null ? "–" : uptimeText(uptime)}</td>
                    <td>
                      <CertCell m={m} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>
      )}
      {proxies.length > 0 && <ProxySummary proxies={proxies} now={lab.now} />}
    </>
  );
}
