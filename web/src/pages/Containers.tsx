import { useId, useMemo, useState } from "react";
import type { Container } from "../api";
import { BoxIcon } from "../components/Icons";
import { PageHeader } from "../components/Page";
import { Segmented } from "../components/Segmented";
import { bytesText, decimal } from "../format";
import { useT, type MessageKey } from "../i18n";
import type { Lab } from "../lab";
import { ServicesEmpty } from "./Services";

type Filter = "all" | "running" | "stopped";

const KNOWN_STATES = ["running", "exited", "paused", "restarting", "created", "dead"];

function StatePill({ c }: { c: Container }) {
  const t = useT();
  const state = c.state === "running" ? (c.health === "unhealthy" ? "warning" : "online") : c.state === "exited" || c.state === "created" ? "stopped" : c.state === "dead" ? "offline" : "warning";
  return (
    <span style={{ display: "inline-flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
      <span className="pill" data-state={state} title={c.status}>
        <span aria-hidden="true" className="pill-dot" />
        {KNOWN_STATES.includes(c.state) ? t(`containers.states.${c.state}` as MessageKey) : c.state}
      </span>
      {c.health && c.state === "running" && (c.health === "unhealthy" || c.health === "starting") && (
        <span className="badge" data-tone={c.health === "unhealthy" ? "critical" : undefined}>
          {t(`containers.${c.health}` as MessageKey)}
        </span>
      )}
    </span>
  );
}

function matches(c: Container, q: string): boolean {
  if (!q) return true;
  const needle = q.toLowerCase();
  return [c.name, c.image, c.stack ?? ""].some((v) => v.toLowerCase().includes(needle));
}

/** Environment -> stack -> containers, in the server's order. */
function group(list: Container[]): { env: string; stacks: { stack: string; items: Container[] }[] }[] {
  const envs = new Map<string, Map<string, Container[]>>();
  for (const c of list) {
    const stacks = envs.get(c.environment) ?? new Map<string, Container[]>();
    const key = c.stack ?? "";
    stacks.set(key, [...(stacks.get(key) ?? []), c]);
    envs.set(c.environment, stacks);
  }
  return [...envs.entries()].map(([env, stacks]) => ({
    env,
    // Containers without a stack go last.
    stacks: [...stacks.entries()].sort(([a], [b]) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b))).map(([stack, items]) => ({ stack, items })),
  }));
}

function EnvTable({ env, stacks }: { env: string; stacks: { stack: string; items: Container[] }[] }) {
  const t = useT();
  const id = useId();
  const items = stacks.flatMap((s) => s.items);
  const running = items.filter((c) => c.state === "running").length;
  return (
    <section className="card table-wrap" aria-labelledby={id}>
      <div style={{ display: "flex", alignItems: "baseline", gap: 10, padding: "16px 16px 4px" }}>
        <h2 id={id} className="section-title">
          {env}
        </h2>
        <span style={{ fontSize: 12, color: "var(--text-muted)" }}>{t("containers.subtitle", { running, count: items.length })}</span>
      </div>
      <table className="table containers-table">
        <colgroup>
          <col />
          <col style={{ width: 210 }} />
          <col style={{ width: 90 }} />
          <col style={{ width: 120 }} />
        </colgroup>
        <thead>
          <tr>
            <th scope="col">{t("containers.name")}</th>
            <th scope="col">{t("containers.state")}</th>
            <th scope="col" className="r">
              <abbr title={t("containers.cpuHelp")} style={{ textDecoration: "none" }}>
                {t("containers.cpu")}
              </abbr>
            </th>
            <th scope="col" className="r">
              {t("containers.memory")}
            </th>
          </tr>
        </thead>
        {stacks.map(({ stack, items: group }) => (
          <tbody key={stack || "-"}>
            <tr className="group-row">
              <th scope="colgroup" colSpan={4}>
                {stack || t("containers.noStack")}
                <span className="num">{group.length}</span>
              </th>
            </tr>
            {group.map((c) => (
              <tr key={c.id}>
                <td>
                  <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
                    <span style={{ fontWeight: 600 }}>{c.name}</span>
                    <span className="mono" style={{ fontSize: 12, color: "var(--text-muted)", wordBreak: "break-all" }}>
                      {c.image}
                    </span>
                  </div>
                </td>
                <td>
                  <StatePill c={c} />
                </td>
                <td className="r num">{c.state === "running" && c.cpuPercent !== undefined ? `${decimal(c.cpuPercent, c.cpuPercent < 10 ? 1 : 0)}%` : "–"}</td>
                <td className="r num">{c.state === "running" && c.memUsedBytes !== undefined ? bytesText(c.memUsedBytes) : "–"}</td>
              </tr>
            ))}
          </tbody>
        ))}
      </table>
    </section>
  );
}

export function Containers({ lab }: { lab: Lab }) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const all = lab.containers ?? [];
  const loading = lab.containers === null;
  const running = all.filter((c) => c.state === "running").length;

  const groups = useMemo(() => {
    const list = all.filter((c) => matches(c, query.trim()) && (filter === "all" || (filter === "running" ? c.state === "running" : c.state !== "running")));
    return group(list);
  }, [all, query, filter]);

  if (!loading && all.length === 0) {
    return (
      <>
        <PageHeader title={t("containers.title")} />
        <ServicesEmpty title={t("containers.emptyTitle")} body={t("containers.emptyBody")} cta={t("containers.connect")} icon={<BoxIcon size={28} />} />
      </>
    );
  }

  return (
    <>
      <PageHeader title={t("containers.title")} subtitle={loading ? undefined : t("containers.subtitle", { running, count: all.length })} />
      <div className="toolbar">
        <label className="search">
          <span className="visually-hidden">{t("containers.search")}</span>
          <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t("containers.searchPlaceholder")} />
        </label>
        <Segmented
          label={t("containers.show")}
          value={filter}
          onChange={setFilter}
          options={[
            { value: "all", label: t("containers.filterAll") },
            { value: "running", label: t("containers.filterRunning") },
            { value: "stopped", label: t("containers.filterStopped") },
          ]}
        />
      </div>
      {loading ? (
        <div className="card skeleton" style={{ height: 240 }} />
      ) : groups.length === 0 ? (
        <p className="muted" role="status">
          {query.trim() ? t("containers.noMatch", { query: query.trim() }) : t("containers.noneShown")}
        </p>
      ) : (
        groups.map((g) => <EnvTable key={g.env} env={g.env} stacks={g.stacks} />)
      )}
    </>
  );
}
