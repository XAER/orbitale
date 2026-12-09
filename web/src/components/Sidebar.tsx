import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import type { StreamStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Link, type Route } from "../router";
import { clampSidebar, SIDEBAR_DEFAULT, SIDEBAR_MAX, SIDEBAR_MIN } from "../settings";
import { BoxIcon, CheckCircleIcon, ChevronsLeftIcon, ChevronsRightIcon, GridIcon, Logo, MoreIcon, PlayIcon, PlugIcon, PulseIcon, ServerIcon, SettingsIcon } from "./Icons";

interface Item {
  href: string;
  label: MessageKey;
  icon: ReactNode;
  pages: Route["page"][];
  planned?: boolean;
}

const MAIN: Item[] = [
  { href: "/", label: "nav.overview", icon: <GridIcon />, pages: ["overview"] },
  { href: "/hosts", label: "nav.hosts", icon: <ServerIcon />, pages: ["hosts", "host", "guest"] },
  { href: "/containers", label: "nav.containers", icon: <BoxIcon />, pages: ["containers"] },
  { href: "/services", label: "nav.services", icon: <CheckCircleIcon />, pages: ["services"] },
  { href: "/network", label: "nav.network", icon: <PulseIcon />, pages: ["network"] },
  { href: "/media", label: "nav.media", icon: <PlayIcon />, pages: ["media"] },
  { href: "/integrations", label: "nav.integrations", icon: <PlugIcon />, pages: ["integrations"] },
];

const SETTINGS: Item = { href: "/settings", label: "nav.settings", icon: <SettingsIcon />, pages: ["settings"] };

/** A count next to a nav item; alert ones are red and keep a dot when collapsed. */
export interface NavMeta {
  text: string;
  /** Screen reader text for an alert, e.g. "2 down". */
  alert?: string;
}

function NavLink({ item, route, meta }: { item: Item; route: Route; meta?: NavMeta }) {
  const t = useT();
  const label = t(item.label);
  const current = item.pages.includes(route.page);
  return (
    <li>
      <Link href={item.href} className="nav-item" data-alert={meta?.alert ? true : undefined} aria-current={current ? "page" : undefined} title={item.planned ? `${label} · ${t("nav.planned")}` : meta?.alert ? `${label} · ${meta.alert}` : label}>
        <span className="nav-icon" aria-hidden="true">
          {item.icon}
        </span>
        <span className="nav-label">{label}</span>
        {meta ? (
          <span className="nav-meta num" data-tone={meta.alert ? "critical" : undefined}>
            <span aria-hidden={meta.alert ? true : undefined}>{meta.text}</span>
            {meta.alert && <span className="visually-hidden">{meta.alert}</span>}
          </span>
        ) : item.planned ? (
          <span className="nav-dot" aria-hidden="true" />
        ) : null}
        {item.planned && <span className="visually-hidden">({t("nav.planned")})</span>}
      </Link>
    </li>
  );
}

/** Drag handle on the sidebar edge. Arrow keys resize too; double-click resets. */
function ResizeHandle({ width, onResize, onCollapse }: { width: number; onResize: (w: number, done: boolean) => void; onCollapse: () => void }) {
  const t = useT();
  const start = useRef<{ x: number; w: number } | null>(null);
  const [dragging, setDragging] = useState(false);
  const down = (e: PointerEvent<HTMLDivElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId);
    start.current = { x: e.clientX, w: width };
    setDragging(true);
  };
  const move = (e: PointerEvent<HTMLDivElement>) => {
    if (start.current) onResize(clampSidebar(start.current.w + e.clientX - start.current.x), false);
  };
  const up = (e: PointerEvent<HTMLDivElement>) => {
    if (!start.current) return;
    const raw = start.current.w + e.clientX - start.current.x;
    start.current = null;
    setDragging(false);
    // Dragging well past the minimum folds the sidebar into the icon rail.
    if (raw < SIDEBAR_MIN - 60) onCollapse();
    else onResize(clampSidebar(raw), true);
  };
  const key = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 48 : 16;
    const next = e.key === "ArrowLeft" ? width - step : e.key === "ArrowRight" ? width + step : e.key === "Home" ? SIDEBAR_MIN : e.key === "End" ? SIDEBAR_MAX : null;
    if (next === null) return;
    e.preventDefault();
    onResize(clampSidebar(next), true);
  };
  return (
    <div
      className="sidebar-resize"
      data-dragging={dragging || undefined}
      role="separator"
      aria-orientation="vertical"
      aria-label={t("nav.resize")}
      aria-valuemin={SIDEBAR_MIN}
      aria-valuemax={SIDEBAR_MAX}
      aria-valuenow={width}
      tabIndex={0}
      title={t("nav.resizeHint")}
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={up}
      onPointerCancel={up}
      onDoubleClick={() => onResize(SIDEBAR_DEFAULT, true)}
      onKeyDown={key}
    />
  );
}

export function Sidebar({
  route,
  meta,
  online,
  status,
  version,
  title,
  width,
  collapsed,
  onResize,
  onCollapsedChange,
}: {
  route: Route;
  /** Counts shown next to nav items, keyed by href. */
  meta: Record<string, NavMeta | undefined>;
  online: number;
  status: StreamStatus;
  version: string;
  title: string;
  width: number;
  collapsed: boolean;
  onResize: (w: number, done: boolean) => void;
  onCollapsedChange: (c: boolean) => void;
}) {
  const t = useT();
  const statusText = status === "live" ? t("status.live") : status === "connecting" ? t("status.connecting") : t("status.reconnecting");
  const agents = t("status.agents", { count: online });
  return (
    <header className="sidebar">
      <Link href="/" className="brand" aria-label={`${title} · ${t("nav.overview")}`}>
        <Logo size={24} />
        <span className="brand-name">{title}</span>
        <span className="brand-version num">{version}</span>
      </Link>
      <nav aria-label={t("app.mainNav")}>
        <ul className="nav-list">
          {MAIN.map((item) => (
            <NavLink key={item.href} item={item} route={route} meta={meta[item.href]} />
          ))}
        </ul>
      </nav>
      <div className="nav-footer">
        <ul className="nav-list">
          <NavLink item={SETTINGS} route={route} />
          <li className="collapse-item">
            <button type="button" className="nav-item" aria-expanded={!collapsed} onClick={() => onCollapsedChange(!collapsed)} title={collapsed ? t("nav.expand") : t("nav.collapse")}>
              <span className="nav-icon" aria-hidden="true">
                {collapsed ? <ChevronsRightIcon /> : <ChevronsLeftIcon />}
              </span>
              <span className="nav-label">{collapsed ? t("nav.expand") : t("nav.collapse")}</span>
              {collapsed && <span className="visually-hidden">{t("nav.expand")}</span>}
            </button>
          </li>
        </ul>
        <div className="conn" role="status" title={`${agents} · ${statusText}`}>
          <span className="conn-dot" data-live={status === "live"} aria-hidden="true" />
          <span className="conn-text" aria-hidden="true">
            <span>{agents}</span>
            <small>{statusText}</small>
          </span>
          <span className="visually-hidden">{`${agents}, ${statusText}`}</span>
        </div>
      </div>
      {!collapsed && <ResizeHandle width={width} onResize={onResize} onCollapse={() => onCollapsedChange(true)} />}
    </header>
  );
}

/** Pages on the phone tab bar; the rest are under More. */
const TABS = ["/", "/hosts", "/services", "/media"];

/**
 * Phone navigation (under 720px): four labelled tabs at the bottom, in
 * thumb reach, and More for the other pages and the theme. The sidebar is
 * hidden there by CSS; this bar is hidden on wider screens.
 */
export function TabBar({ route, meta, theme, onToggleTheme }: { route: Route; meta: Record<string, NavMeta | undefined>; theme: "dark" | "light"; onToggleTheme: () => void }) {
  const t = useT();
  const sheet = useRef<HTMLDialogElement>(null);
  const tabs = MAIN.filter((i) => TABS.includes(i.href));
  const more = [...MAIN.filter((i) => !TABS.includes(i.href)), SETTINGS];
  const moreCurrent = more.some((i) => i.pages.includes(route.page));
  const moreAlert = more.some((i) => meta[i.href]?.alert);
  // Close the sheet when a link inside it changes the page.
  useEffect(() => {
    sheet.current?.close();
  }, [route]);
  return (
    <nav className="tabbar" aria-label={t("app.mainNav")}>
      <ul>
        {tabs.map((item) => {
          const current = item.pages.includes(route.page);
          const m = meta[item.href];
          return (
            <li key={item.href}>
              <Link href={item.href} className="tab" aria-current={current ? "page" : undefined}>
                <span className="tab-icon" aria-hidden="true" data-alert={m?.alert ? true : undefined}>
                  {item.icon}
                </span>
                <span>{t(item.label)}</span>
                {m?.alert && <span className="visually-hidden">{m.alert}</span>}
              </Link>
            </li>
          );
        })}
        <li>
          <button type="button" className="tab" aria-haspopup="dialog" aria-current={moreCurrent ? "page" : undefined} onClick={() => sheet.current?.showModal()}>
            <span className="tab-icon" aria-hidden="true" data-alert={moreAlert || undefined}>
              <MoreIcon />
            </span>
            <span>{t("nav.more")}</span>
          </button>
        </li>
      </ul>
      <dialog ref={sheet} className="sheet" aria-label={t("nav.more")} onClick={(e) => e.target === e.currentTarget && sheet.current?.close()}>
        <ul className="sheet-list">
          {more.map((item) => (
            <NavLink key={item.href} item={item} route={route} meta={meta[item.href]} />
          ))}
          <li>
            <button type="button" className="nav-item" onClick={onToggleTheme}>
              <span className="nav-icon" aria-hidden="true">
                {theme === "dark" ? "☀" : "☾"}
              </span>
              <span className="nav-label">{t(theme === "dark" ? "nav.lightTheme" : "nav.darkTheme")}</span>
            </button>
          </li>
        </ul>
        <button type="button" className="btn sheet-close" onClick={() => sheet.current?.close()}>
          {t("common.close")}
        </button>
      </dialog>
    </nav>
  );
}
