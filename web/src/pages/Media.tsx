import { useId, type ReactNode } from "react";
import type { Media, MediaStream, MediaTorrent } from "../api";
import { Meter } from "../components/HostCard";
import { AlertIcon, CheckIcon, DownloadIcon, PlayIcon } from "../components/Icons";
import { KpiTile } from "../components/KpiTile";
import { PhotoPanel } from "../components/PhotoPanel";
import { PageHeader } from "../components/Page";
import { bytes, bytesText, decimal } from "../format";
import { useDuration, useI18n, useT, type MessageKey } from "../i18n";
import type { Lab } from "../lab";
import { ServicesEmpty } from "./Services";

/** Download speed in bytes per second, as torrent clients show it. */
function speed(bps: number): string {
  const b = bytes(bps);
  return `${b.value} ${b.unit}/s`;
}

const LIBRARY_TYPES = ["movies", "shows", "episodes", "music", "songs", "books", "photos", "misc"];

function StreamCard({ s, server }: { s: MediaStream; server: string }) {
  const t = useT();
  const who = [s.user, s.device || s.client].filter(Boolean).join(" · ");
  return (
    <article className="card media-stream" aria-label={`${s.title}, ${who}`}>
      <div style={{ display: "flex", alignItems: "flex-start", gap: 10, minWidth: 0 }}>
        <div style={{ minWidth: 0, flex: 1 }}>
          <strong className="media-title">{s.title}</strong>
          {s.subtitle && <span className="muted media-sub">{s.subtitle}</span>}
        </div>
        <span className="pill" data-state={s.paused ? "stopped" : "online"}>
          <span aria-hidden="true" className="pill-dot" />
          {s.paused ? t("media.paused") : t("media.playing")}
        </span>
      </div>
      <Meter label={t("media.progress")} hideLabel kind="progress" pct={s.progress} text={`${decimal(s.progress, 0)}%`} />
      <div className="media-meta">
        <span>{who}</span>
        <span className="media-tags">
          <span className="tag" data-tone={s.transcode ? "warning" : undefined}>
            {s.transcode ? t("media.transcode") : t("media.direct")}
          </span>
          {s.kbps ? <span className="num">{decimal(s.kbps / 1000, 1)} Mb/s</span> : null}
          <span className="muted">{server}</span>
        </span>
      </div>
    </article>
  );
}

function Libraries({ servers }: { servers: Media[] }) {
  const t = useT();
  const withLibs = servers.filter((m) => (m.libraries?.length ?? 0) > 0);
  if (withLibs.length === 0) return null;
  return (
    <section className="card" style={{ padding: 20, display: "flex", flexDirection: "column", gap: 14 }} aria-labelledby="h-libraries">
      <h2 id="h-libraries" className="section-title">
        {t("media.libraries")}
      </h2>
      {withLibs.map((m) => (
        <div key={m.instance} style={{ display: "flex", flexDirection: "column", gap: 8 }}>
          <span style={{ fontSize: 13, color: "var(--text-secondary)" }}>
            {m.name || m.app} <span className="muted">· {[m.name && m.name !== m.app ? m.app : "", m.version].filter(Boolean).join(" ")}</span>
          </span>
          <ul className="lib-list">
            {m.libraries!.map((l) => (
              <li key={`${l.name ?? ""}-${l.type}`}>
                <span className="num">{decimal(l.count, 0)}</span>
                <span>{l.name || (LIBRARY_TYPES.includes(l.type) ? t(`media.lib.${l.type}` as MessageKey) : l.type)}</span>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </section>
  );
}

function TorrentState({ state }: { state: string }) {
  const t = useT();
  const known = ["downloading", "seeding", "paused", "queued", "checking", "error", "stalled"];
  const tone = state === "error" ? "offline" : state === "downloading" || state === "seeding" ? "online" : state === "stalled" ? "warning" : "stopped";
  return (
    <span className="pill" data-state={tone}>
      <span aria-hidden="true" className="pill-dot" />
      {known.includes(state) ? t(`media.torrent.${state}` as MessageKey) : state}
    </span>
  );
}

function DownloadsCard({ m }: { m: Media }) {
  const t = useT();
  const duration = useDuration();
  const id = useId();
  const tr = m.transfer;
  const list: MediaTorrent[] = m.torrents ?? [];
  return (
    <section className="card" style={{ padding: 20, display: "flex", flexDirection: "column", gap: 14, minWidth: 0 }} aria-labelledby={id}>
      <header className="media-card-head">
        <span className="type-icon" aria-hidden="true">
          <DownloadIcon />
        </span>
        <div style={{ minWidth: 0 }}>
          <h2 id={id} className="section-title">
            {m.name || m.app}
          </h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {[m.app, m.version].filter(Boolean).join(" ")}
          </span>
        </div>
      </header>
      {tr && (
        <dl className="dns-stats">
          <div>
            <dt>{t("media.down")}</dt>
            <dd className="num">{speed(tr.downBps)}</dd>
          </div>
          <div>
            <dt>{t("media.up")}</dt>
            <dd className="num">{speed(tr.upBps)}</dd>
          </div>
          <div>
            <dt>{t("media.torrentCounts")}</dt>
            <dd style={{ fontSize: 15, fontWeight: 500, letterSpacing: 0 }}>{t("media.torrentSummary", { down: tr.downloading, seed: tr.seeding, total: tr.total })}</dd>
          </div>
          {tr.errored > 0 && (
            <div>
              <dt>{t("media.errors")}</dt>
              <dd className="num" style={{ color: "var(--status-critical-ink)" }}>
                {tr.errored}
              </dd>
            </div>
          )}
        </dl>
      )}
      {list.length === 0 ? (
        <p className="muted" style={{ margin: 0, fontSize: 13 }}>
          {t("media.noActive")}
        </p>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{t("media.name")}</th>
                <th>{t("media.state")}</th>
                <th style={{ width: "28%" }}>{t("media.progress")}</th>
                <th className="r">{t("media.down")}</th>
                <th className="r">{t("media.eta")}</th>
              </tr>
            </thead>
            <tbody>
              {list.map((x, i) => (
                <tr key={`${x.name}-${i}`}>
                  <td className="media-cell">
                    <span className="media-name" title={x.name}>
                      {x.name}
                    </span>
                    <span className="muted num">{bytesText(x.size)}</span>
                  </td>
                  <td>
                    <TorrentState state={x.state} />
                  </td>
                  <td>
                    <Meter label={t("media.progress")} hideLabel kind="progress" pct={x.progress} text={`${decimal(x.progress, x.progress < 10 ? 1 : 0)}%`} />
                  </td>
                  <td className="r num">{x.downBps > 0 ? speed(x.downBps) : x.upBps > 0 ? `↑ ${speed(x.upBps)}` : "–"}</td>
                  <td className="r num">{x.eta ? duration(x.eta) : "–"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function ArrCard({ m }: { m: Media }) {
  const t = useT();
  const { locale } = useI18n();
  const id = useId();
  const queue = m.queue ?? [];
  const upcoming = m.upcoming ?? [];
  const day = (s: number) => new Date(s * 1000).toLocaleDateString(locale, { weekday: "short", day: "numeric", month: "short" });
  const time = (s: number) => new Date(s * 1000).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
  return (
    <section className="card" style={{ padding: 20, display: "flex", flexDirection: "column", gap: 14, minWidth: 0 }} aria-labelledby={id}>
      <header className="media-card-head">
        <span className="type-icon" aria-hidden="true">
          <span style={{ fontWeight: 700 }}>{m.app.slice(0, 1)}</span>
        </span>
        <div style={{ minWidth: 0, flex: 1 }}>
          <h2 id={id} className="section-title">
            {m.name || m.app}
          </h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {[m.app, m.version].filter(Boolean).join(" ")}
          </span>
        </div>
        {m.missing != null && (
          <span className="tag" data-tone={m.missing > 0 ? "warning" : undefined}>
            {t("media.missing", { count: m.missing })}
          </span>
        )}
      </header>
      {(m.health ?? []).map((h) => (
        <p key={h.message} className="form-error" style={{ margin: 0, color: h.level === "error" ? undefined : "var(--status-warning-ink)" }}>
          <AlertIcon size={16} />
          {h.message}
        </p>
      ))}
      <div className="media-split">
        <div>
          <h3 className="media-h3">{t("media.queue", { count: queue.length })}</h3>
          {queue.length === 0 ? (
            <p className="muted media-none">{t("media.queueEmpty")}</p>
          ) : (
            <ul className="media-rows">
              {queue.map((q, i) => (
                <li key={`${q.title}-${i}`}>
                  <div className="media-row-head">
                    <span className="media-name" title={q.title}>
                      {q.title}
                    </span>
                    <span className="muted num">{q.timeLeft}</span>
                  </div>
                  <Meter label={t("media.progress")} hideLabel kind="progress" pct={q.progress} text={`${decimal(q.progress, 0)}%`} />
                  {q.problem && (
                    <span className="media-problem">
                      <AlertIcon size={14} />
                      {q.problem}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
        <div>
          <h3 className="media-h3">{t("media.upcoming")}</h3>
          {upcoming.length === 0 ? (
            <p className="muted media-none">{t("media.upcomingEmpty")}</p>
          ) : (
            <ul className="media-rows">
              {upcoming.map((u, i) => (
                <li key={`${u.title}-${u.at}-${i}`} className="media-upcoming">
                  <span className="num muted media-when">
                    {day(u.at)}
                    <br />
                    {time(u.at)}
                  </span>
                  <span style={{ minWidth: 0, flex: 1 }}>
                    <span className="media-name" title={u.title}>
                      {u.title}
                    </span>
                    {u.subtitle && <span className="muted media-sub">{["digital", "physical", "cinema"].includes(u.subtitle) ? t(`media.release.${u.subtitle}` as MessageKey) : u.subtitle}</span>}
                  </span>
                  {u.hasFile && (
                    <span style={{ color: "var(--status-good-ink)", display: "inline-flex" }} title={t("media.hasFile")}>
                      <CheckIcon size={14} />
                      <span className="visually-hidden">{t("media.hasFile")}</span>
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </section>
  );
}

export function MediaPage({ lab, actions }: { lab: Lab; actions: ReactNode }) {
  const t = useT();
  const all = lab.media ?? [];
  const photos = lab.photos ?? [];
  const loading = lab.media === null;
  const servers = all.filter((m) => m.kind === "server");
  const downloads = all.filter((m) => m.kind === "downloads");
  const arrs = all.filter((m) => m.kind === "arr");
  const streams = servers.flatMap((m) => (m.streams ?? []).map((s) => ({ s, server: m.name || m.app })));
  const transcodes = streams.filter((x) => x.s.transcode).length;
  const down = downloads.reduce((a, m) => a + (m.transfer?.downBps ?? 0), 0);
  const up = downloads.reduce((a, m) => a + (m.transfer?.upBps ?? 0), 0);
  const queued = arrs.reduce((a, m) => a + (m.queue?.length ?? 0), 0);
  const missing = arrs.reduce((a, m) => a + (m.missing ?? 0), 0);

  const photoCount = photos.reduce((a, p) => a + p.photos + p.videos, 0);
  const photoUsage = photos.reduce((a, p) => a + p.usage, 0);

  if (!loading && all.length === 0 && photos.length === 0) {
    return (
      <>
        <PageHeader title={t("media.title")}>{actions}</PageHeader>
        <ServicesEmpty title={t("media.emptyTitle")} body={t("media.emptyBody")} cta={t("media.connect")} icon={<PlayIcon size={28} />} />
      </>
    );
  }

  const downB = bytes(down);
  return (
    <>
      <PageHeader title={t("media.title")} subtitle={loading || servers.length === 0 ? undefined : t("media.subtitle", { count: streams.length })}>
        {actions}
      </PageHeader>
      <section aria-label="KPI" className="grid-kpi">
        {servers.length > 0 && (
          <KpiTile label={t("media.kpiStreams")} value={String(streams.length)} sub={t("media.kpiTranscodes", { count: transcodes })} color={lab.palette[0] ?? ""} loading={loading} />
        )}
        {downloads.length > 0 && <KpiTile label={t("media.down")} value={downB.value} unit={`${downB.unit}/s`} sub={`↑ ${speed(up)}`} color={lab.palette[1] ?? ""} loading={loading} />}
        {arrs.length > 0 && <KpiTile label={t("media.kpiQueue")} value={String(queued)} sub={t("media.kpiApps", { count: arrs.length })} color={lab.palette[2] ?? ""} loading={loading} />}
        {arrs.length > 0 && <KpiTile label={t("media.kpiMissing")} value={String(missing)} color={lab.palette[3] ?? ""} loading={loading} />}
        {photos.length > 0 && <KpiTile label={t("photos.kpi")} value={decimal(photoCount, 0)} sub={bytesText(photoUsage)} color={lab.palette[4] ?? ""} loading={loading} />}
      </section>

      {servers.length > 0 && (
        <section aria-labelledby="h-streams" style={{ display: "flex", flexDirection: "column", gap: 12 }}>
          <h2 id="h-streams" className="section-title">
            {t("media.nowPlaying")}
          </h2>
          {streams.length === 0 ? (
            <p className="card muted" style={{ margin: 0, padding: 18, fontSize: 13 }}>
              {t("media.nothingPlaying")}
            </p>
          ) : (
            <div className="grid-hosts">
              {streams.map(({ s, server }) => (
                <StreamCard key={`${server}-${s.id}`} s={s} server={server} />
              ))}
            </div>
          )}
        </section>
      )}
      <Libraries servers={servers} />
      {photos.map((p) => (
        <PhotoPanel key={p.instance} lib={p} />
      ))}
      {downloads.map((m) => (
        <DownloadsCard key={m.instance} m={m} />
      ))}
      {arrs.length > 0 && (
        <div className="grid-charts">
          {arrs.map((m) => (
            <ArrCard key={m.instance} m={m} />
          ))}
        </div>
      )}
    </>
  );
}
