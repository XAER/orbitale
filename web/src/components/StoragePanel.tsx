import { useId } from "react";
import type { Storage } from "../api";
import { bytesText, percent } from "../format";
import { useT, type MessageKey } from "../i18n";
import { sourceName } from "../pages/Hosts";
import { Meter } from "./HostCard";

const KNOWN = ["normal", "degraded", "crashed", "warning", "attention", "failing", "repairing", "not_use"];

/** Healthy means DSM says "normal"; an empty status is unknown, not a problem. */
export function healthy(status: string): boolean {
  return status === "" || status === "normal";
}

/** Volumes and disks that are not healthy, by display name. */
export function storageProblems(s: Storage): string[] {
  return [
    ...s.volumes.filter((v) => !healthy(v.status)).map((v) => v.name),
    ...s.disks.filter((d) => !healthy(d.status) || (d.smart !== undefined && d.smart !== "" && d.smart !== "normal")).map((d) => d.name),
  ];
}

function HealthPill({ status }: { status: string }) {
  const t = useT();
  if (status === "") return <span className="muted">–</span>;
  const state = status === "normal" ? "online" : status === "crashed" || status === "failing" ? "offline" : status === "not_use" ? "stopped" : "warning";
  return (
    <span className="pill" data-state={state}>
      <span aria-hidden="true" className="pill-dot" />
      {KNOWN.includes(status) ? t(`storage.state.${status}` as MessageKey) : status}
    </span>
  );
}

/** RAID names from DSM, e.g. shr_with_1_disk_protect → SHR-1, raid_5 → RAID 5; ZFS names such as RAIDZ2 stay as they are. */
function raidText(raid: string | undefined): string {
  if (!raid) return "–";
  const shr = /^shr_with_(\d)_disk_protect$/i.exec(raid);
  if (shr) return `SHR-${shr[1]}`;
  if (/raidz\d|mirror|stripe|draid/i.test(raid)) return raid.toUpperCase();
  const r = /^raid_?(\w+)$/i.exec(raid);
  if (r) return `RAID ${r[1]!.toUpperCase()}`;
  return raid.replace(/_/g, " ").toUpperCase();
}

/** Health of a NAS's volumes and disks. */
export function StoragePanel({ storage }: { storage: Storage }) {
  const t = useT();
  const id = useId();
  return (
    <section className="card table-wrap" aria-labelledby={id}>
      <div style={{ display: "flex", flexWrap: "wrap", alignItems: "baseline", gap: 10, padding: "16px 16px 4px" }}>
        <h2 id={id} className="section-title">
          {t("storage.title")}
        </h2>
        <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{t("storage.subtitle", { source: sourceName(storage.source) })}</span>
      </div>
      {storage.volumes.length > 0 && (
        <table className="table">
          <caption className="visually-hidden">{t("storage.volumes")}</caption>
          <thead>
            <tr>
              <th scope="col">{t("storage.volume")}</th>
              <th scope="col">{t("storage.status")}</th>
              <th scope="col" style={{ width: "34%" }}>
                {t("storage.used")}
              </th>
              <th scope="col" className="r">
                {t("storage.size")}
              </th>
              <th scope="col" className="hide-sm">
                {t("storage.raid")}
              </th>
            </tr>
          </thead>
          <tbody>
            {storage.volumes.map((v) => {
              const pct = v.totalBytes > 0 ? (v.usedBytes / v.totalBytes) * 100 : 0;
              return (
                <tr key={v.id}>
                  <th scope="row" style={{ fontWeight: 600 }}>
                    {v.name}
                    {v.fs && (
                      <span className="num" style={{ display: "block", fontSize: 12, fontWeight: 400, color: "var(--text-muted)" }}>
                        {v.fs}
                      </span>
                    )}
                  </th>
                  <td>
                    <HealthPill status={v.status} />
                  </td>
                  <td>{v.totalBytes > 0 ? <Meter label={v.name} hideLabel pct={pct} text={`${percent(pct)}%`} /> : "–"}</td>
                  <td className="r num">
                    {bytesText(v.usedBytes)} / {bytesText(v.totalBytes)}
                  </td>
                  <td className="hide-sm num">{raidText(v.raid)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      {storage.disks.length > 0 && (
        <table className="table">
          <caption className="visually-hidden">{t("storage.disks")}</caption>
          <thead>
            <tr>
              <th scope="col">{t("storage.disk")}</th>
              <th scope="col">{t("storage.status")}</th>
              <th scope="col" className="hide-sm">
                {t("storage.smart")}
              </th>
              <th scope="col" className="r">
                {t("storage.temp")}
              </th>
              <th scope="col" className="r">
                {t("storage.size")}
              </th>
            </tr>
          </thead>
          <tbody>
            {storage.disks.map((d) => (
              <tr key={d.id}>
                <th scope="row" style={{ fontWeight: 600 }}>
                  {d.name}
                  {d.model && (
                    <span className="num" style={{ display: "block", fontSize: 12, fontWeight: 400, color: "var(--text-muted)" }}>
                      {d.model}
                    </span>
                  )}
                </th>
                <td>
                  <HealthPill status={d.status} />
                </td>
                <td className="hide-sm">
                  <HealthPill status={d.smart ?? ""} />
                </td>
                <td className="r num">{d.tempC !== undefined ? `${Math.round(d.tempC)} °C` : "–"}</td>
                <td className="r num">{d.sizeBytes > 0 ? bytesText(d.sizeBytes) : "–"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
