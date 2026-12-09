import type { ReactNode } from "react";
import { RANGES, type RangeKey } from "../api";
import { useT } from "../i18n";
import { loadErrorText } from "./Auth";

/** Parts of a page subtitle; a tone colours the part that is a problem. */
export type SummaryPart = { text: string; tone?: "warning" | "critical" } | false | null | undefined | "";

/** Joins the parts of a page subtitle with middle dots. */
export function Summary({ parts }: { parts: SummaryPart[] }) {
  const shown = parts.filter((p): p is { text: string; tone?: "warning" | "critical" } => !!p);
  return (
    <>
      {shown.map((p, i) => (
        <span key={i} className="summary-part" data-tone={p.tone}>
          {i > 0 && <span aria-hidden="true"> · </span>}
          {p.text}
        </span>
      ))}
    </>
  );
}

export function PageHeader({ title, subtitle, before, children }: { title: string; subtitle?: ReactNode; before?: ReactNode; children?: ReactNode }) {
  return (
    <div className="page-header">
      <div className="page-title">
        {before}
        <h1>{title}</h1>
        {subtitle && <p>{subtitle}</p>}
      </div>
      {children}
    </div>
  );
}

export function RangePicker({ value, onChange }: { value: RangeKey; onChange: (r: RangeKey) => void }) {
  const t = useT();
  return (
    <div className="segmented" role="group" aria-label={t("common.timeRange")}>
      {RANGES.map((r) => (
        <button key={r} type="button" aria-pressed={r === value} onClick={() => onChange(r)}>
          {r}
        </button>
      ))}
    </div>
  );
}

export function ThemeToggle({ theme, onToggle }: { theme: "dark" | "light"; onToggle: () => void }) {
  const t = useT();
  return (
    <button type="button" className="btn theme-toggle" onClick={onToggle} aria-label={t("common.toggleTheme")} title={t("common.toggleTheme")}>
      <span aria-hidden="true">{theme === "dark" ? "☀" : "☾"}</span>
    </button>
  );
}

export function ChartCard({ title, sub, children, error, empty }: { title: string; sub?: string; children: ReactNode; error: string | null; empty: boolean }) {
  const t = useT();
  return (
    <section className="panel" aria-label={title} style={{ display: "flex", flexDirection: "column", gap: 12, minWidth: 0 }}>
      <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
        <h2 style={{ margin: 0, fontSize: 16, fontWeight: 600 }}>{title}</h2>
        {sub && <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{sub}</span>}
      </div>
      {error ? (
        <p role="alert" style={{ margin: 0, color: "var(--status-critical-ink)", fontSize: 13 }}>
          {loadErrorText(error)}
        </p>
      ) : empty ? (
        <p style={{ margin: 0, color: "var(--text-muted)", fontSize: 13, minHeight: 120 }}>{t("common.noData")}</p>
      ) : (
        children
      )}
    </section>
  );
}

export const RES_LABEL: Record<string, string> = { raw: "10 s", "1m": "1 min", "1h": "1 h" };
