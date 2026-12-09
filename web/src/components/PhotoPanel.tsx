import { useId } from "react";
import type { PhotoLibrary } from "../api";
import { bytesText, decimal } from "../format";
import { useT, type MessageKey } from "../i18n";
import { Meter } from "./HostCard";
import { AppLogo, TriangleIcon } from "./Icons";

const JOB_NAMES = [
  "thumbnailGeneration",
  "metadataExtraction",
  "videoConversion",
  "faceDetection",
  "facialRecognition",
  "smartSearch",
  "duplicateDetection",
  "backgroundTask",
  "storageTemplateMigration",
  "migration",
  "search",
  "sidecar",
  "library",
  "notifications",
  "backupDatabase",
  "ocr",
];

/** "thumbnailGeneration" → "Thumbnail generation", for queues added by newer Immich versions. */
function humanize(name: string): string {
  const s = name.replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
  return s.charAt(0).toUpperCase() + s.slice(1);
}

const count = (n: number) => decimal(n, 0);

/**
 * Immich on the Media page: library totals, the disk that holds it, how much
 * each user takes, and the background jobs (thumbnails, faces, search) still
 * to run or failed.
 */
export function PhotoPanel({ lib }: { lib: PhotoLibrary }) {
  const t = useT();
  const id = useId();
  const jobName = (n: string) => (JOB_NAMES.includes(n) ? t(`photos.job.${n}` as MessageKey) : humanize(n));
  const busy = lib.jobs.filter((j) => j.active + j.waiting + (j.delayed ?? 0) + j.failed > 0 || j.paused).sort((a, b) => b.active - a.active || b.waiting + b.failed - (a.waiting + a.failed));
  const queued = lib.jobs.reduce((a, j) => a + j.active + j.waiting + (j.delayed ?? 0), 0);
  const failed = lib.jobs.reduce((a, j) => a + j.failed, 0);
  const diskPct = lib.disk && lib.disk.size > 0 ? (lib.disk.used / lib.disk.size) * 100 : null;
  const title = /immich/i.test(lib.name) ? lib.name : t("photos.title", { name: lib.name });

  return (
    <section className="panel photo-panel" aria-labelledby={id}>
      <header className="media-card-head" style={{ flexWrap: "wrap" }}>
        <AppLogo name={lib.source || "immich"} />
        <div style={{ minWidth: 0, flex: "1 1 160px" }}>
          <h2 id={id} className="section-title">
            {title}
          </h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {["Immich", lib.version].filter(Boolean).join(" ")}
          </span>
        </div>
        {lib.latestVersion && (
          <span className="tag" data-tone="warning">
            <TriangleIcon size={14} />
            {t("photos.update", { version: lib.latestVersion })}
          </span>
        )}
      </header>

      <dl className="dns-stats">
        <div>
          <dt>{t("photos.photos")}</dt>
          <dd className="num">
            {count(lib.photos)}
            <small>{t("photos.videos", { count: lib.videos, n: count(lib.videos) })}</small>
          </dd>
        </div>
        <div>
          <dt>{t("photos.library")}</dt>
          <dd className="num">
            {bytesText(lib.usage)}
            <small>{lib.usagePhotos != null && lib.usageVideos != null ? t("photos.librarySplit", { photos: bytesText(lib.usagePhotos), videos: bytesText(lib.usageVideos) }) : " "}</small>
          </dd>
        </div>
        {lib.disk && diskPct != null && (
          <div>
            <dt>{t("photos.disk")}</dt>
            <dd className="num" style={{ color: diskPct >= 90 ? "var(--status-critical-ink)" : undefined }}>
              {decimal(diskPct, 0)}%<small>{t("photos.diskFree", { free: bytesText(lib.disk.free), size: bytesText(lib.disk.size) })}</small>
            </dd>
          </div>
        )}
        <div>
          <dt>{t("photos.jobs")}</dt>
          <dd className="num">
            {count(queued)}
            <small style={failed > 0 ? { color: "var(--status-critical-ink)" } : undefined}>{failed > 0 ? t("photos.jobsFailed", { count: failed }) : t("photos.jobsOk")}</small>
          </dd>
        </div>
      </dl>

      <div className="media-split">
        <div>
          <h3 className="media-h3">{t("photos.users")}</h3>
          {lib.users.length === 0 ? (
            <p className="muted media-none">{t("photos.noUsers")}</p>
          ) : (
            <ul className="media-rows">
              {lib.users.map((u) => (
                <li key={u.name}>
                  <div className="media-row-head">
                    <span className="media-name" title={u.name}>
                      {u.name}
                    </span>
                    <span className="num" style={{ fontSize: 12, whiteSpace: "nowrap" }}>
                      {u.quota ? t("photos.quota", { used: bytesText(u.usage), quota: bytesText(u.quota) }) : bytesText(u.usage)}
                    </span>
                  </div>
                  <span className="muted num" style={{ fontSize: 12 }}>
                    {t("photos.userCounts", { photos: count(u.photos), videos: count(u.videos) })}
                    {u.quota ? "" : ` · ${t("photos.unlimited")}`}
                  </span>
                  {u.quota ? <Meter label={t("photos.space")} hideLabel pct={Math.min(100, (u.usage / u.quota) * 100)} text={`${decimal(Math.min(100, (u.usage / u.quota) * 100), 0)}%`} /> : null}
                </li>
              ))}
            </ul>
          )}
        </div>
        <div>
          <h3 className="media-h3">{t("photos.queues")}</h3>
          {busy.length === 0 ? (
            <p className="muted media-none">{t("photos.queuesIdle")}</p>
          ) : (
            <ul className="media-rows">
              {busy.map((j) => (
                <li key={j.name}>
                  <div className="media-row-head">
                    <span className="media-name">{jobName(j.name)}</span>
                    <span className="media-tags">
                      {j.paused && <span className="tag">{t("photos.paused")}</span>}
                      {j.failed > 0 && (
                        <span className="pill" data-state="offline">
                          {t("photos.failed", { count: j.failed })}
                        </span>
                      )}
                    </span>
                  </div>
                  <span className="muted num" style={{ fontSize: 12 }}>
                    {t("photos.queueCounts", { active: count(j.active), waiting: count(j.waiting + (j.delayed ?? 0)) })}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </section>
  );
}
