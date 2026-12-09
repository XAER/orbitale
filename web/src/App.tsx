import { useEffect, useMemo, useState, type CSSProperties } from "react";
import { useAppearance } from "./appearance";
import { AuthProvider } from "./auth";
import { useLiveHosts, type HostSnapshot } from "./api";
import { AlertIcon } from "./components/Icons";
import { RangePicker, ThemeToggle } from "./components/Page";
import { Sidebar, TabBar, type NavMeta } from "./components/Sidebar";
import { useScrollCue } from "./scrollcue";
import { I18nProvider, resolveLocale, useT } from "./i18n";
import type { Lab } from "./lab";
import { GuestDetail } from "./pages/GuestDetail";
import { HostDetail } from "./pages/HostDetail";
import { Integrations } from "./pages/Integrations";
import { Hosts } from "./pages/Hosts";
import { Containers } from "./pages/Containers";
import { NotFound, SettingsPage } from "./pages/Misc";
import { Services } from "./pages/Services";
import { MediaPage } from "./pages/Media";
import { Network } from "./pages/Network";
import { Overview } from "./pages/Overview";
import { useRoute } from "./router";
import { useSettings, type Settings } from "./settings";

/** The server's version: "v0.1.0", a dev build's "dev", "" while loading. */
function useVersion(): string {
  const [v, setV] = useState("");
  useEffect(() => {
    fetch("/api/v1/version")
      .then((r) => (r.ok ? (r.json() as Promise<{ version: string }>) : null))
      .then((d) => {
        if (!d?.version) return;
        // Builds between releases look like 0.1.0-3-gabc1234: show the release.
        const m = /^\d+\.\d+\.\d+/.exec(d.version);
        setV(m ? `v${m[0]}${m[0] === d.version ? "" : "+"}` : d.version);
      })
      .catch(() => undefined);
  }, []);
  return v;
}
const SERIES_VARS = ["--series-1", "--series-2", "--series-3", "--series-4", "--series-5", "--series-6", "--series-7", "--series-8"];

function useCssColors(names: string[], theme: string): string[] {
  return useMemo(() => {
    const cs = getComputedStyle(document.documentElement);
    return names.map((n) => cs.getPropertyValue(n).trim());
    // theme is a dependency on purpose: colours change with it
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [names.join(), theme]);
}

function useNow(offset: number): number {
  const [now, setNow] = useState(() => Date.now() / 1000 + offset);
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now() / 1000 + offset), 5000);
    return () => window.clearInterval(id);
  }, [offset]);
  return now;
}

/** Colour follows the host, not its rank: assigned by name order, stable while hosts stay. */
function useHostColors(hosts: HostSnapshot[] | null, palette: string[]): Map<string, string> {
  const names = (hosts ?? []).map((h) => h.name).join("\n");
  return useMemo(
    () => new Map(names ? names.split("\n").map((n, i) => [n, palette[i % palette.length] ?? "currentColor"]) : []),
    [names, palette],
  );
}

function Shell({ settings, update, theme }: { settings: Settings; update: (p: Partial<Settings>) => void; theme: "dark" | "light" }) {
  useScrollCue();
  const t = useT();
  const route = useRoute();
  const { hosts, guests, monitors, containers, dns, storage, media, values, proxies, tailnets, photos, status, serverOffset } = useLiveHosts();
  const now = useNow(serverOffset);
  const version = useVersion();
  const palette = useCssColors(SERIES_VARS, theme);
  const colors = useHostColors(hosts, palette);
  const list = hosts ?? [];

  const [appearance, setAppearance] = useAppearance();
  const labTitle = appearance.title || "Orbitale";
  // Live width while dragging; saved to settings when the drag ends.
  const [dragWidth, setDragWidth] = useState<number | null>(null);
  const sidebarWidth = dragWidth ?? settings.sidebarWidth;

  const down = (monitors ?? []).filter((m) => m.status === "down").length;
  const navMeta: Record<string, NavMeta | undefined> = {
    "/hosts": list.length > 0 ? { text: String(list.length) } : undefined,
    "/containers": containers?.length ? { text: String(containers.filter((c) => c.state === "running").length) } : undefined,
    "/services": down > 0 ? { text: String(down), alert: t("overview.servicesDown", { count: down }) } : monitors?.length ? { text: String(monitors.length) } : undefined,
  };
  const streams = (media ?? []).reduce((a, m) => a + (m.streams?.length ?? 0), 0);
  navMeta["/media"] = streams > 0 ? { text: String(streams) } : undefined;
  const lab: Lab = { hosts, guests, monitors, containers, dns, storage, media, values, proxies, tailnets, photos, status, now, colors, palette, range: settings.range, setRange: (range) => update({ range }) };
  const actions = (
    <>
      <RangePicker value={settings.range} onChange={lab.setRange} />
      <ThemeToggle theme={theme} onToggle={() => update({ theme: theme === "dark" ? "light" : "dark" })} />
    </>
  );

  let page;
  switch (route.page) {
    case "overview":
      page = <Overview lab={lab} actions={actions} />;
      break;
    case "hosts":
      page = <Hosts lab={lab} actions={<ThemeToggle theme={theme} onToggle={() => update({ theme: theme === "dark" ? "light" : "dark" })} />} />;
      break;
    case "host":
      page = <HostDetail lab={lab} name={route.name} actions={actions} />;
      break;
    case "guest":
      page = <GuestDetail lab={lab} id={route.id} actions={actions} />;
      break;
    case "network":
      page = <Network lab={lab} actions={actions} />;
      break;
    case "containers":
      page = <Containers lab={lab} />;
      break;
    case "media":
      page = <MediaPage lab={lab} actions={<ThemeToggle theme={theme} onToggle={() => update({ theme: theme === "dark" ? "light" : "dark" })} />} />;
      break;
    case "services":
      page = <Services lab={lab} actions={actions} />;
      break;
    case "integrations":
      page = <Integrations />;
      break;
    case "settings":
      page = <SettingsPage settings={settings} update={update} version={version} appearance={appearance} setAppearance={setAppearance} />;
      break;
    default:
      page = <NotFound />;
  }

  useEffect(() => {
    const titles: Record<string, string> = {
      overview: t("nav.overview"),
      hosts: t("nav.hosts"),
      host: route.page === "host" ? route.name : "",
      guest: route.page === "guest" ? (guests?.find((g) => g.id === route.id)?.name ?? "") : "",
      containers: t("nav.containers"),
      services: t("nav.services"),
      network: t("nav.network"),
      media: t("nav.media"),
      integrations: t("nav.integrations"),
      settings: t("nav.settings"),
      notFound: t("notFound.title"),
    };
    document.title = `${titles[route.page] ?? ""} · ${labTitle}`;
  }, [route, t, guests, labTitle]);

  return (
    <div className="shell" data-collapsed={settings.sidebarCollapsed} style={{ "--sidebar-w": `${sidebarWidth}px` } as CSSProperties}>
      <a className="skip-link" href="#main">
        {t("app.skipToContent")}
      </a>
      <Sidebar
        route={route}
        meta={navMeta}
        online={list.filter((h) => h.online).length}
        status={status}
        version={version}
        title={labTitle}
        width={sidebarWidth}
        collapsed={settings.sidebarCollapsed}
        onResize={(w, done) => {
          setDragWidth(done ? null : w);
          if (done) update({ sidebarWidth: w });
        }}
        onCollapsedChange={(c) => update({ sidebarCollapsed: c })}
      />
      <main id="main" className="main" tabIndex={-1}>
        {status === "reconnecting" && (
          <div role="status" className="notice" data-tone="warning">
            <AlertIcon />
            {t("status.reconnecting")}
          </div>
        )}
        {page}
      </main>
      <TabBar route={route} meta={navMeta} theme={theme} onToggleTheme={() => update({ theme: theme === "dark" ? "light" : "dark" })} />
    </div>
  );
}

export default function App() {
  const [settings, update, theme] = useSettings();
  const locale = resolveLocale(settings.locale);
  return (
    <I18nProvider locale={locale}>
      <AuthProvider>
        <Shell settings={settings} update={update} theme={theme} />
      </AuthProvider>
    </I18nProvider>
  );
}
