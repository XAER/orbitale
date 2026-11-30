import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { ACCENT_PRESETS, applyAppearance, type Appearance } from "../appearance";
import { useAuth } from "../auth";
import { useT, type MessageKey } from "../i18n";
import { errorText, FormError, LoginForm, SetupForm } from "./Auth";
import { CheckIcon } from "./Icons";

function Segmented<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="segmented" role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === value} aria-pressed={o.value === value} onClick={() => onChange(o.value)} style={{ fontFamily: "var(--font-ui)" }}>
          {o.label}
        </button>
      ))}
    </div>
  );
}

/**
 * Lab-wide look: saved on the server and applied on every screen. Changes
 * preview live and are reverted if the page is left without saving.
 */
export function AppearanceEditor({ appearance, onSaved }: { appearance: Appearance; onSaved: (a: Appearance) => void }) {
  const t = useT();
  const { status, refresh } = useAuth();
  const [draft, setDraft] = useState<Appearance>(appearance);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [login, setLogin] = useState(false);
  const canEdit = status?.authenticated === true;
  const dirty = JSON.stringify(draft) !== JSON.stringify(appearance);

  useEffect(() => setDraft(appearance), [appearance]);
  // Live preview; the saved look comes back when leaving the page.
  useEffect(() => applyAppearance(draft), [draft]);
  useEffect(() => () => applyAppearance(appearance), [appearance]);

  const set = (patch: Partial<Appearance>) => {
    setDraft((d) => ({ ...d, ...patch }));
    setSaved(false);
  };
  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      const out = await api<Appearance>("PUT", "/api/v1/appearance", draft);
      onSaved(out);
      setSaved(true);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) void refresh();
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const accent = draft.accent ?? "";
  return (
    <section className="card" aria-labelledby="h-look">
      <div style={{ padding: "18px 20px 6px" }}>
        <h2 id="h-look" className="section-title">
          {t("look.title")}
        </h2>
        <p className="muted" style={{ margin: "4px 0 0", fontSize: 13 }}>
          {t("look.subtitle")}
        </p>
      </div>
      {!canEdit && (
        <div className="field" style={{ gridTemplateColumns: "1fr" }}>
          {login && status?.setupRequired ? (
            <SetupForm onDone={() => void refresh()} />
          ) : login ? (
            <LoginForm onDone={() => void refresh()} />
          ) : (
            <div
              style={{
                display: "flex",
                alignItems: "center",
                gap: 12,
                flexWrap: "wrap",
              }}
            >
              <span className="muted">{t("look.loginToEdit")}</span>
              <button type="button" className="btn" onClick={() => setLogin(true)}>
                {t("auth.login")}
              </button>
            </div>
          )}
        </div>
      )}
      <fieldset
        disabled={!canEdit}
        style={{
          border: 0,
          margin: 0,
          padding: 0,
          minWidth: 0,
          opacity: canEdit ? 1 : 0.6,
        }}
      >
        <legend className="visually-hidden">{t("look.title")}</legend>
        <div className="field">
          <label htmlFor="look-title">{t("look.labName")}</label>
          <div>
            <input
              id="look-title"
              className="input"
              style={{ maxWidth: 320 }}
              value={draft.title ?? ""}
              placeholder="Orbitale"
              maxLength={40}
              onChange={(e) => set({ title: e.target.value })}
              aria-describedby="look-title-help"
            />
            <small id="look-title-help">{t("look.labNameHelp")}</small>
          </div>
        </div>
        <div className="field">
          <span className="field-label" id="look-accent">
            {t("look.accent")}
          </span>
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 8,
              flexWrap: "wrap",
            }}
            role="radiogroup"
            aria-labelledby="look-accent"
          >
            <button
              type="button"
              className="swatch"
              role="radio"
              aria-checked={!accent}
              title={t("look.default")}
              aria-label={t("look.default")}
              onClick={() => set({ accent: undefined })}
              data-default
            >
              {!accent && <CheckIcon size={14} />}
            </button>
            {ACCENT_PRESETS.slice(1).map((c) => (
              <button key={c} type="button" className="swatch" role="radio" aria-checked={accent === c} aria-label={c} title={c} style={{ background: c }} onClick={() => set({ accent: c })}>
                {accent === c && <CheckIcon size={14} />}
              </button>
            ))}
            <label className="swatch-custom">
              <input type="color" value={accent || ACCENT_PRESETS[0]} onChange={(e) => set({ accent: e.target.value })} />
              <span>{t("look.custom")}</span>
            </label>
          </div>
        </div>
        <div className="field">
          <span className="field-label">{t("look.font")}</span>
          <Segmented
            label={t("look.font")}
            value={draft.font ?? "inter"}
            onChange={(font) => set({ font: font === "inter" ? undefined : font })}
            options={(["inter", "system", "mono"] as const).map((v) => ({
              value: v,
              label: t(`look.fonts.${v}` as MessageKey),
            }))}
          />
        </div>
        <div className="field">
          <span className="field-label">{t("look.radius")}</span>
          <Segmented
            label={t("look.radius")}
            value={draft.radius ?? "default"}
            onChange={(radius) => set({ radius: radius === "default" ? undefined : radius })}
            options={(["sharp", "default", "round"] as const).map((v) => ({
              value: v,
              label: t(`look.radii.${v}` as MessageKey),
            }))}
          />
        </div>
        <div className="field">
          <span className="field-label">{t("look.density")}</span>
          <Segmented
            label={t("look.density")}
            value={draft.density ?? "comfortable"}
            onChange={(density) => set({ density: density === "comfortable" ? undefined : density })}
            options={(["comfortable", "compact"] as const).map((v) => ({
              value: v,
              label: t(`look.densities.${v}` as MessageKey),
            }))}
          />
        </div>
        {canEdit && (
          <div className="field" style={{ gridTemplateColumns: "1fr" }}>
            <FormError message={error} />
            <div
              style={{
                display: "flex",
                gap: 8,
                alignItems: "center",
                flexWrap: "wrap",
              }}
            >
              <button type="button" className="btn btn-primary" disabled={!dirty || busy} onClick={() => void save()}>
                {t("integrations.save")}
              </button>
              <button type="button" className="btn" disabled={!dirty || busy} onClick={() => setDraft(appearance)}>
                {t("look.discard")}
              </button>
              <button
                type="button"
                className="btn"
                disabled={busy}
                onClick={() =>
                  set({
                    title: undefined,
                    accent: undefined,
                    font: undefined,
                    radius: undefined,
                    density: undefined,
                  })
                }
              >
                {t("look.reset")}
              </button>
              <span role="status" className="muted" style={{ fontSize: 13 }}>
                {saved && !dirty ? t("look.saved") : dirty ? t("look.unsaved") : ""}
              </span>
            </div>
          </div>
        )}
      </fieldset>
    </section>
  );
}
