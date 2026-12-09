import type { ReactNode } from "react";
import { RANGES, type RangeKey } from "../api";
import type { Appearance } from "../appearance";
import { AppearanceEditor } from "../components/AppearanceEditor";
import { PageHeader } from "../components/Page";
import { TrustedCAs } from "../components/TrustedCAs";
import { LOCALES, browserLocale, useT } from "../i18n";
import { Link } from "../router";
import type { Settings as SettingsT, ThemePref } from "../settings";

export function SettingsPage({
  settings,
  update,
  version,
  appearance,
  setAppearance,
}: {
  settings: SettingsT;
  update: (p: Partial<SettingsT>) => void;
  version: string;
  appearance: Appearance;
  setAppearance: (a: Appearance) => void;
}) {
  const t = useT();
  const autoName = LOCALES.find((l) => l.code === browserLocale())?.name ?? "English";
  return (
    <>
      <PageHeader title={t("settings.title")} subtitle={t("settings.subtitle")} />
      <section className="card" aria-labelledby="h-appearance">
        <div style={{ padding: "18px 20px 6px" }}>
          <h2 id="h-appearance" className="section-title">
            {t("settings.appearance")}
          </h2>
          <p className="muted" style={{ margin: "4px 0 0", fontSize: 13 }}>
            {t("settings.thisBrowser")}
          </p>
        </div>
        <div className="field">
          <label htmlFor="s-lang">{t("settings.language")}</label>
          <div>
            <select id="s-lang" className="select" value={settings.locale} onChange={(e) => update({ locale: e.target.value })} aria-describedby="s-lang-help">
              <option value="auto">{t("settings.languageAuto", { name: autoName })}</option>
              {LOCALES.map((l) => (
                <option key={l.code} value={l.code} lang={l.code}>
                  {l.name}
                </option>
              ))}
            </select>
            <small id="s-lang-help">{t("settings.languageHelp")}</small>
          </div>
        </div>
        <div className="field">
          <label htmlFor="s-theme">{t("settings.theme")}</label>
          <select id="s-theme" className="select" value={settings.theme} onChange={(e) => update({ theme: e.target.value as ThemePref })}>
            <option value="system">{t("settings.themeSystem")}</option>
            <option value="dark">{t("settings.themeDark")}</option>
            <option value="light">{t("settings.themeLight")}</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor="s-range">{t("settings.defaultRange")}</label>
          <select id="s-range" className="select" value={settings.range} onChange={(e) => update({ range: e.target.value as RangeKey })}>
            {RANGES.map((r) => (
              <option key={r} value={r}>
                {r}
              </option>
            ))}
          </select>
        </div>
      </section>

      <AppearanceEditor appearance={appearance} onSaved={setAppearance} />

      <TrustedCAs />

      <section className="card" aria-labelledby="h-about">
        <h2 id="h-about" className="section-title" style={{ padding: "18px 20px 6px" }}>
          {t("settings.about")}
        </h2>
        <div className="field">
          <span className="field-label">{t("settings.version")}</span>
          <span className="mono">{version}</span>
        </div>
        <div className="field">
          <span className="field-label">{t("settings.license")}</span>
          <span>AGPL-3.0</span>
        </div>
      </section>
    </>
  );
}

export function NotFound({ actions }: { actions?: ReactNode }) {
  const t = useT();
  return (
    <>
      <PageHeader title={t("notFound.title")} subtitle={t("notFound.body")}>
        {actions}
      </PageHeader>
      <p>
        <Link href="/">{t("notFound.home")}</Link>
      </p>
    </>
  );
}
