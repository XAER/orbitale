import { useEffect, useMemo, useState, type ReactNode } from "react";
import { combineByHost, useSeries } from "../api";
import { DNSPanel } from "../components/DNSPanel";
import { ChartCard, PageHeader, RES_LABEL } from "../components/Page";
import { ProxyPanel, routeHasIssue } from "../components/ProxyPanel";
import { Segmented } from "../components/Segmented";
import { SpeedtestPanel } from "../components/SpeedtestPanel";
import { TailnetPanel } from "../components/TailnetPanel";
import { TimeChart, type ChartSeries } from "../components/TimeChart";
import { bitrateText } from "../format";
import { useT } from "../i18n";
import type { Lab } from "../lab";
import { Link } from "../router";

/** Anchors of the page's sections; /network#net-proxy opens on the proxies. */
export const NETWORK_SECTIONS = { traffic: "net-traffic", internet: "net-internet", dns: "net-dns", proxy: "net-proxy", vpn: "net-vpn" } as const;

/**
 * Opening /network#net-proxy scrolls to that section, but panels above it
 * (charts, speed tests) grow as their data arrives and push it down. For a
 * few seconds, keep the section in view until the person scrolls themselves.
 */
function useKeepHashInView() {
  useEffect(() => {
    const id = decodeURIComponent(window.location.hash.slice(1));
    if (!id) return;
    let done = false;
    const stop = () => {
      done = true;
    };
    const ro = new ResizeObserver(() => {
      if (!done) document.getElementById(id)?.scrollIntoView({ block: "start" });
    });
    ro.observe(document.body);
    const events = ["wheel", "touchstart", "keydown", "mousedown"] as const;
    events.forEach((e) => window.addEventListener(e, stop, { passive: true, once: true }));
    const timer = window.setTimeout(stop, 4000);
    return () => {
      ro.disconnect();
      window.clearTimeout(timer);
      events.forEach((e) => window.removeEventListener(e, stop));
    };
  }, []);
}

/**
 * Everything between the lab and the outside: traffic per host, internet
 * speed, DNS filtering, reverse proxies and the mesh VPN. Sections appear
 * only for what is connected, with an index on top to jump between them.
 */
export function Network({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  useKeepHashInView();
  const [proxyFilter, setProxyFilter] = useState<"all" | "issues">("all");
  const rx = useSeries("net_rx_bits_per_sec", lab.range);
  const tx = useSeries("net_tx_bits_per_sec", lab.range);
  const toSeries = (data: typeof rx.data): ChartSeries[] => combineByHost(data).map((s) => ({ name: s.host, color: lab.colors.get(s.host) ?? "currentColor", points: s.points }));
  const rxSeries = useMemo(() => toSeries(rx.data), [rx.data, lab.colors]); // eslint-disable-line react-hooks/exhaustive-deps
  const txSeries = useMemo(() => toSeries(tx.data), [tx.data, lab.colors]); // eslint-disable-line react-hooks/exhaustive-deps
  const sub = `${lab.range} · ${rx.data ? RES_LABEL[rx.data.resolution] : ""}`;
  const list = lab.hosts ?? [];
  const speedtests = (lab.values ?? []).filter((v) => v.source === "speedtest");
  const dns = lab.dns ?? [];
  const proxies = lab.proxies ?? [];
  const tailnets = lab.tailnets ?? [];
  const proxyIssues = proxies.flatMap((p) => p.routes ?? []).filter((r) => routeHasIssue(r, lab.now)).length;
  const offline = tailnets.flatMap((n) => n.devices ?? []).filter((d) => !d.online).length;

  const sections = [
    { id: NETWORK_SECTIONS.traffic, label: t("network.sections.traffic"), show: true, note: "" },
    { id: NETWORK_SECTIONS.internet, label: t("network.sections.internet"), show: speedtests.length > 0, note: "" },
    { id: NETWORK_SECTIONS.dns, label: t("network.sections.dns"), show: dns.length > 0, note: "" },
    { id: NETWORK_SECTIONS.proxy, label: t("network.sections.proxy"), show: proxies.length > 0, note: proxyIssues ? t("network.sections.issues", { count: proxyIssues }) : "" },
    { id: NETWORK_SECTIONS.vpn, label: t("network.sections.vpn"), show: tailnets.length > 0, note: offline ? t("network.sections.offline", { count: offline }) : "" },
  ].filter((s) => s.show);

  return (
    <>
      <PageHeader title={t("network.title")} subtitle={sections.map((s) => s.label).join(" · ")}>
        {actions}
      </PageHeader>

      {sections.length > 1 && (
        <nav className="chips section-nav" aria-label={t("network.sections.label")}>
          {sections.map((s) => (
            <a key={s.id} className="chip" href={`#${s.id}`}>
              {s.label}
              {s.note && (
                <span className="chip-note" data-tone={s.id === NETWORK_SECTIONS.proxy ? "critical" : undefined}>
                  {s.note}
                </span>
              )}
            </a>
          ))}
        </nav>
      )}

      <div id={NETWORK_SECTIONS.traffic} className="net-section" role="region" aria-label={t("network.sections.traffic")}>
        <div className="grid-charts">
          <ChartCard title={t("network.rxByHost")} sub={sub} error={rx.error} empty={!!rx.data && rxSeries.length === 0}>
            <TimeChart series={rxSeries} format={bitrateText} label={t("network.rxByHost")} />
          </ChartCard>
          <ChartCard title={t("network.txByHost")} sub={sub} error={tx.error} empty={!!tx.data && txSeries.length === 0}>
            <TimeChart series={txSeries} format={bitrateText} label={t("network.txByHost")} />
          </ChartCard>
        </div>
        {list.length > 0 && (
          <section className="card table-wrap" aria-labelledby="h-net-now">
            <h2 id="h-net-now" className="section-title" style={{ padding: "16px 16px 4px" }}>
              {t("network.current")}
            </h2>
            <table className="table">
              <thead>
                <tr>
                  <th scope="col">{t("hosts.name")}</th>
                  <th scope="col" className="r">
                    ↓ {t("metric.download")}
                  </th>
                  <th scope="col" className="r">
                    ↑ {t("metric.upload")}
                  </th>
                </tr>
              </thead>
              <tbody>
                {list.map((h) => (
                  <tr key={h.name}>
                    <td>
                      <Link href={`/hosts/${encodeURIComponent(h.name)}`} className="row-link">
                        {h.name}
                      </Link>
                    </td>
                    <td className="r num">{h.online ? bitrateText(h.netRxBitsPerSec) : "–"}</td>
                    <td className="r num">{h.online ? bitrateText(h.netTxBitsPerSec) : "–"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
      </div>

      {speedtests.length > 0 && (
        <div id={NETWORK_SECTIONS.internet} className="net-section" role="region" aria-label={t("network.sections.internet")}>
          {speedtests.map((st) => (
            <SpeedtestPanel key={st.instance} set={st} range={lab.range} palette={lab.palette} now={lab.now} />
          ))}
        </div>
      )}

      {dns.length > 0 && (
        <div id={NETWORK_SECTIONS.dns} className="net-section" role="region" aria-label={t("network.sections.dns")}>
          {dns.map((d) => (
            <DNSPanel key={d.instance} dns={d} palette={lab.palette} />
          ))}
        </div>
      )}

      {proxies.length > 0 && (
        <div id={NETWORK_SECTIONS.proxy} className="net-section" role="region" aria-label={t("network.sections.proxy")}>
          <div className="proxy-filter">
            <Segmented
              label={t("services.filter")}
              value={proxyFilter}
              onChange={setProxyFilter}
              options={[
                { value: "all", label: t("services.filterAll") },
                { value: "issues", label: proxyIssues ? `${t("services.filterIssues")} · ${proxyIssues}` : t("services.filterIssues") },
              ]}
            />
          </div>
          {proxies.map((p) => (
            <ProxyPanel key={p.instance} proxy={p} now={lab.now} issuesOnly={proxyFilter === "issues"} />
          ))}
        </div>
      )}

      {tailnets.length > 0 && (
        <div id={NETWORK_SECTIONS.vpn} className="net-section" role="region" aria-label={t("network.sections.vpn")}>
          {tailnets.map((n) => (
            <TailnetPanel key={n.instance} net={n} now={lab.now} />
          ))}
        </div>
      )}
    </>
  );
}
