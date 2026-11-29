import type { ReactNode } from "react";
import { t } from "../i18n";
import { BoxIcon, CheckCircleIcon, GridIcon, Logo, PlugIcon, PulseIcon, ServerIcon, SettingsIcon } from "./Icons";

function NavItem({ icon, label, current, badge, soon }: { icon: ReactNode; label: string; current?: boolean; badge?: string; soon?: boolean }) {
  return (
    <a
      href={current ? "/" : undefined}
      aria-current={current ? "page" : undefined}
      aria-disabled={soon || undefined}
      title={soon ? "Coming soon" : undefined}
      style={{
        display: "flex",
        alignItems: "center",
        gap: 12,
        padding: "10px 12px",
        borderRadius: 10,
        textDecoration: "none",
        fontWeight: 500,
        color: current ? "var(--text-primary)" : "var(--text-secondary)",
        background: current ? "var(--surface-2)" : "transparent",
        opacity: soon ? 0.55 : 1,
        cursor: soon ? "default" : "pointer",
      }}
    >
      <span style={{ color: current ? "var(--accent)" : undefined, display: "inline-flex" }}>{icon}</span>
      {label}
      {badge && (
        <span className="num" style={{ marginLeft: "auto", fontSize: 12, color: "var(--text-muted)" }}>
          {badge}
        </span>
      )}
    </a>
  );
}

export function Sidebar({ hostCount, online, status }: { hostCount: number; online: number; status: string }) {
  return (
    <nav
      aria-label="Main"
      style={{
        flex: "1 1 232px",
        maxWidth: "100%",
        padding: "24px 16px",
        borderRight: "1px solid var(--border)",
        background: "var(--surface-nav)",
        display: "flex",
        flexDirection: "column",
        gap: 28,
      }}
    >
      <div style={{ display: "flex", alignItems: "center", gap: 10, padding: "0 8px" }}>
        <Logo />
        <span style={{ fontWeight: 700, fontSize: 17, letterSpacing: "-0.01em" }}>Orbitale</span>
        <span className="num" style={{ marginLeft: "auto", fontSize: 11, color: "var(--text-muted)" }}>
          v0.1
        </span>
      </div>
      <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
        <NavItem icon={<GridIcon />} label={t.overview} current />
        <NavItem icon={<ServerIcon />} label={t.hosts} badge={String(hostCount)} soon />
        <NavItem icon={<BoxIcon />} label={t.containers} soon />
        <NavItem icon={<CheckCircleIcon />} label={t.services} soon />
        <NavItem icon={<PulseIcon />} label={t.network} soon />
        <NavItem icon={<PlugIcon />} label={t.integrations} soon />
      </div>
      <div style={{ marginTop: "auto", display: "flex", flexDirection: "column", gap: 8 }}>
        <NavItem icon={<SettingsIcon />} label={t.settings} soon />
        <div className="card" role="status" style={{ display: "flex", alignItems: "center", gap: 10, padding: 12, borderRadius: 12 }}>
          <span
            aria-hidden="true"
            style={{
              width: 8,
              height: 8,
              borderRadius: 4,
              background: status === "live" ? "var(--status-good)" : "var(--status-warning)",
              boxShadow: status === "live" ? "0 0 0 4px rgb(10 172 35 / .18)" : "none",
            }}
          />
          <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
            <span style={{ fontSize: 13, fontWeight: 500 }}>{t.agentsConnected(online)}</span>
            <span style={{ fontSize: 11, color: "var(--text-muted)" }}>{status === "live" ? t.live : status === "connecting" ? t.connecting : t.reconnecting}</span>
          </div>
        </div>
      </div>
    </nav>
  );
}
