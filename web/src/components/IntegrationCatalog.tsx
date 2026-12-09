import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useT, type MessageKey } from "../i18n";
import { PlugIcon } from "./Icons";

export interface CatalogType {
  type: string;
  name: string;
  category?: string;
  /** Dashboard Icons name; the server fetches and keeps the image. */
  icon?: string;
}

/** Category order in the catalog; unknown ones go last. */
const CATEGORIES = ["virtualization", "storage", "network", "monitoring", "media", "home"] as const;

/**
 * Extra search words per type, in English and Italian, for what people look
 * for rather than product names ("dns", "torrent", "vpn").
 */
const KEYWORDS: Record<string, string> = {
  proxmox: "vm lxc hypervisor virtualization virtualizzazione cluster",
  portainer: "docker containers stack compose",
  docker: "containers stack compose socket",
  synology: "nas dsm storage disks dischi raid volumes",
  truenas: "nas zfs pool storage disks dischi",
  unraid: "nas array parity parità storage disks dischi",
  adguard: "dns adblock ad blocker pubblicità",
  pihole: "dns adblock ad blocker pubblicità",
  traefik: "reverse proxy https tls ssl certificates certificati routers",
  caddy: "reverse proxy https tls ssl certificates certificati",
  npm: "nginx reverse proxy https tls ssl certificates certificati letsencrypt",
  tailscale: "vpn wireguard mesh devices dispositivi",
  uptimekuma: "uptime monitor status ping https",
  speedtest: "internet speed velocità bandwidth banda isp",
  forgejo: "git gitea ci actions repository pull requests issues",
  jellyfin: "emby streaming movies film tv series serie",
  plex: "streaming movies film tv series serie",
  arr: "sonarr radarr lidarr series serie movies film music musica downloads",
  qbittorrent: "torrent downloads download",
  transmission: "torrent downloads download",
  immich: "photos foto videos backup gallery galleria",
  homeassistant: "smart home domotica sensors sensori iot entities entità",
  jsonapi: "custom personalizzata rest http api generic generica values valori",
};

/** The product's logo, or a plug when it has none or it cannot be loaded. */
export function TypeIcon({ type, icon, size = 36 }: { type: string; icon?: string; size?: number }) {
  const [state, setState] = useState<"loading" | "ok" | "failed">("loading");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    setState("loading");
    setAttempt(0);
  }, [type]);
  // The server downloads logos in the background the first time they are
  // asked for: try once more a little later.
  useEffect(() => {
    if (state !== "failed" || attempt > 0) return;
    const timer = window.setTimeout(() => {
      setAttempt(1);
      setState("loading");
    }, 5000);
    return () => window.clearTimeout(timer);
  }, [state, attempt]);
  const style = { width: size, height: size };
  return (
    <span className={state === "ok" ? "type-icon type-logo" : "type-icon"} style={style} aria-hidden="true">
      {state !== "ok" && <PlugIcon />}
      {icon && state !== "failed" && (
        <img
          src={`/api/v1/integrations/types/${encodeURIComponent(type)}/icon${attempt ? "?retry=1" : ""}`}
          alt=""
          width={size - 10}
          height={size - 10}
          decoding="async"
          style={state === "ok" ? undefined : { position: "absolute", width: 1, height: 1, opacity: 0 }}
          onLoad={() => setState("ok")}
          onError={() => setState("failed")}
        />
      )}
    </span>
  );
}

const SearchGlyph = () => (
  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <circle cx="11" cy="11" r="7" />
    <path d="m20 20-3.5-3.5" />
  </svg>
);

/** Lowercase without accents, so "metéo" finds "meteo". */
function fold(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();
}

/**
 * The service picker of the wizard: search, category filters and a grid of
 * products with their logos, grouped by category.
 */
export function IntegrationCatalog({
  types,
  configured,
  onChoose,
  header,
  footer,
}: {
  types: CatalogType[];
  /** How many instances of each type exist already. */
  configured: Record<string, number>;
  onChoose: (type: string) => void;
  header: ReactNode;
  footer: ReactNode;
}) {
  const t = useT();
  const id = useId();
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState<string>("all");
  const search = useRef<HTMLInputElement>(null);

  useEffect(() => {
    // Typing right away is the fastest path with a keyboard; on touch
    // screens it would pop the keyboard over the catalog, so skip it there.
    if (window.matchMedia?.("(pointer: fine)").matches) search.current?.focus({ preventScroll: true });
  }, []);

  const description = (type: string) => {
    const key = `integrations.types.${type}.description` as MessageKey;
    const text = t(key);
    return text === key ? "" : text;
  };
  const categoryLabel = (c: string) => t(`integrations.categories.${c}` as MessageKey);

  const items = useMemo(
    () =>
      types.map((d) => {
        const cat = d.category ?? "home";
        return { ...d, cat, haystack: fold([d.name, d.type, KEYWORDS[d.type] ?? "", description(d.type), categoryLabel(cat)].join(" ")) };
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [types, t],
  );

  const q = fold(query.trim());
  const matching = items.filter((d) => !q || q.split(/\s+/).every((w) => d.haystack.includes(w)));
  const shown = matching.filter((d) => category === "all" || d.cat === category);
  const order = (c: string) => {
    const i = (CATEGORIES as readonly string[]).indexOf(c);
    return i < 0 ? CATEGORIES.length : i;
  };
  const cats = [...new Set(items.map((d) => d.cat))].sort((a, b) => order(a) - order(b));
  const count = (c: string) => matching.filter((d) => c === "all" || d.cat === c).length;
  const groups = cats.map((c) => ({ cat: c, list: shown.filter((d) => d.cat === c).sort((a, b) => a.name.localeCompare(b.name)) })).filter((g) => g.list.length > 0);

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" && shown.length === 1) {
      e.preventDefault();
      onChoose(shown[0]!.type);
    }
  };
  const reset = () => {
    setQuery("");
    setCategory("all");
    search.current?.focus();
  };

  return (
    <section className="panel catalog" aria-labelledby={`${id}-h`}>
      {header}
      <div className="catalog-head">
        <h2 id={`${id}-h`} className="section-title">
          {t("integrations.chooseType")}
        </h2>
        <span className="muted" style={{ fontSize: 13 }}>
          {t("integrations.catalogCount", { count: types.length })}
        </span>
      </div>

      <div className="catalog-tools">
        <label className="search-field">
          <SearchGlyph />
          <span className="visually-hidden">{t("integrations.searchLabel")}</span>
          <input
            ref={search}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onKey}
            placeholder={t("integrations.searchPlaceholder")}
            enterKeyHint="search"
            autoComplete="off"
            spellCheck={false}
          />
        </label>
        <div className="chips" role="group" aria-label={t("integrations.filterLabel")}>
          {["all", ...cats].map((c) => {
            const n = count(c);
            return (
              <button key={c} type="button" className="chip" aria-pressed={category === c} disabled={n === 0 && category !== c} onClick={() => setCategory(c)}>
                {c === "all" ? t("integrations.categories.all") : categoryLabel(c)}
                <span className="chip-count num">{n}</span>
              </button>
            );
          })}
        </div>
      </div>

      <p className="visually-hidden" aria-live="polite">
        {t("integrations.results", { count: shown.length })}
      </p>

      {groups.length === 0 ? (
        <div className="catalog-empty">
          <p style={{ margin: 0 }}>{q ? t("integrations.noMatch", { query: query.trim() }) : t("integrations.noneInCategory")}</p>
          <button type="button" className="btn" onClick={reset}>
            {t("integrations.clearFilters")}
          </button>
        </div>
      ) : (
        groups.map((g) => (
          <section key={g.cat} className="catalog-group" aria-labelledby={`${id}-${g.cat}`}>
            <h3 id={`${id}-${g.cat}`}>
              {categoryLabel(g.cat)}
              <span className="muted num">{g.list.length}</span>
            </h3>
            <ul className="grid-types">
              {g.list.map((d) => {
                const n = configured[d.type] ?? 0;
                const desc = description(d.type);
                return (
                  <li key={d.type}>
                    <button type="button" className="type-card" onClick={() => onChoose(d.type)}>
                      <span className="type-head">
                        <TypeIcon type={d.type} icon={d.icon} size={40} />
                        <span style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
                          <strong>{d.name}</strong>
                          {n > 0 && <span className="type-added">{t("integrations.alreadyAdded", { count: n })}</span>}
                        </span>
                      </span>
                      {desc && <span className="type-desc">{desc}</span>}
                    </button>
                  </li>
                );
              })}
            </ul>
          </section>
        ))
      )}
      {footer}
    </section>
  );
}
