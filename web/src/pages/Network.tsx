import { useMemo, type ReactNode } from "react";
import { combineByHost, useSeries } from "../api";
import { DNSPanel } from "../components/DNSPanel";
import { SpeedtestPanel } from "../components/SpeedtestPanel";
import { ChartCard, PageHeader, RES_LABEL } from "../components/Page";
import { TimeChart, type ChartSeries } from "../components/TimeChart";
import { bitrateText } from "../format";
import { useT } from "../i18n";
import type { Lab } from "../lab";
import { Link } from "../router";

export function Network({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  const rx = useSeries("net_rx_bits_per_sec", lab.range);
  const tx = useSeries("net_tx_bits_per_sec", lab.range);
  const toSeries = (data: typeof rx.data): ChartSeries[] => combineByHost(data).map((s) => ({ name: s.host, color: lab.colors.get(s.host) ?? "currentColor", points: s.points }));
  const rxSeries = useMemo(() => toSeries(rx.data), [rx.data, lab.colors]); // eslint-disable-line react-hooks/exhaustive-deps
  const txSeries = useMemo(() => toSeries(tx.data), [tx.data, lab.colors]); // eslint-disable-line react-hooks/exhaustive-deps
  const sub = `${lab.range} · ${rx.data ? RES_LABEL[rx.data.resolution] : ""}`;
  const list = lab.hosts ?? [];
  const speedtests = (lab.values ?? []).filter((v) => v.source === "speedtest");

  return (
    <>
      <PageHeader title={t("network.title")} subtitle={t("network.subtitle")}>
        {actions}
      </PageHeader>
      <div className="grid-charts">
        <ChartCard title={t("network.rxByHost")} sub={sub} error={rx.error} empty={!!rx.data && rxSeries.length === 0}>
          <TimeChart series={rxSeries} format={bitrateText} label={t("network.rxByHost")} />
        </ChartCard>
        <ChartCard title={t("network.txByHost")} sub={sub} error={tx.error} empty={!!tx.data && txSeries.length === 0}>
          <TimeChart series={txSeries} format={bitrateText} label={t("network.txByHost")} />
        </ChartCard>
      </div>
      {speedtests.map((st) => (
        <SpeedtestPanel key={st.instance} set={st} range={lab.range} palette={lab.palette} now={lab.now} />
      ))}
      {(lab.dns ?? []).map((d) => (
        <DNSPanel key={d.instance} dns={d} palette={lab.palette} />
      ))}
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
    </>
  );
}
