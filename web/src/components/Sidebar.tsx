import type { ReactNode } from "react";
import type { StreamStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Link, type Route } from "../router";
import { BoxIcon, CheckCircleIcon, GridIcon, Logo, PlugIcon, PulseIcon, ServerIcon, SettingsIcon } from "./Icons";

interface Item {
  href: string;
  label: MessageKey;
  icon: ReactNode;
  pages: Route["page"][];
  planned?: boolean;
}

const MAIN: Item[] = [
  { href: "/", label: "nav.overview", icon: <GridIcon />, pages: ["overview"] },
  { href: "/hosts", label: "nav.hosts", icon: <ServerIcon />, pages: ["hosts", "host"] },
  { href: "/containers", label: "nav.containers", icon: <BoxIcon />, pages: ["containers"], planned: true },
  { href: "/services", label: "nav.services", icon: <CheckCircleIcon />, pages: ["services"], planned: true },
  { href: "/network", label: "nav.network", icon: <PulseIcon />, pages: ["network"] },
  { href: "/integrations", label: "nav.integrations", icon: <PlugIcon />, pages: ["integrations"], planned: true },
];

const SETTINGS: Item = { href: "/settings", label: "nav.settings", icon: <SettingsIcon />, pages: ["settings"] };

function NavLink({ item, route, meta }: { item: Item; route: Route; meta?: string }) {
  const t = useT();
  const label = t(item.label);
  const current = item.pages.includes(route.page);
  return (
    <li>
      <Link
        href={item.href}
        className="nav-item"
        aria-current={current ? "page" : undefined}
        title={item.planned ? `${label} · ${t("nav.planned")}` : label}
      >
        <span className="nav-icon" aria-hidden="true">
          {item.icon}
        </span>
        <span className="nav-label">{label}</span>
        {meta ? (
          <span className="nav-meta num">{meta}</span>
        ) : item.planned ? (
          <span className="nav-dot" aria-hidden="true" />
        ) : null}
        {item.planned && <span className="visually-hidden">({t("nav.planned")})</span>}
      </Link>
    </li>
  );
}

export function Sidebar({ route, hostCount, online, status, version }: { route: Route; hostCount: number; online: number; status: StreamStatus; version: string }) {
  const t = useT();
  const statusText = status === "live" ? t("status.live") : status === "connecting" ? t("status.connecting") : t("status.reconnecting");
  const agents = t("status.agents", { count: online });
  return (
    <header className="sidebar">
      <Link href="/" className="brand" aria-label={`Orbitale · ${t("nav.overview")}`}>
        <Logo size={24} />
        <span className="brand-name">Orbitale</span>
        <span className="brand-version num">{version}</span>
      </Link>
      <nav aria-label={t("app.mainNav")}>
        <ul className="nav-list">
          {MAIN.map((item) => (
            <NavLink key={item.href} item={item} route={route} meta={item.href === "/hosts" && hostCount > 0 ? String(hostCount) : undefined} />
          ))}
        </ul>
      </nav>
      <div className="nav-footer">
        <ul className="nav-list">
          <NavLink item={SETTINGS} route={route} />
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
    </header>
  );
}
