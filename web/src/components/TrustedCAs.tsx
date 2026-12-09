import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, ApiError } from "../api";
import { useAuth } from "../auth";
import { useI18n, useT } from "../i18n";
import { errorText, FormError } from "./Auth";
import { TrashIcon } from "./Icons";

interface TrustedCA {
  id: string;
  subject: string;
  issuer: string;
  notAfter: number;
  isCA: boolean;
  selfSigned: boolean;
}

/** CA certificates trusted by integrations, e.g. the root of Caddy's local CA. */
export function TrustedCAs() {
  const t = useT();
  const { locale } = useI18n();
  const { status } = useAuth();
  const [cas, setCAs] = useState<TrustedCA[] | null>(null);
  const [pem, setPem] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [field, setField] = useState<string | undefined>();
  const canEdit = status?.authenticated === true;

  const load = useCallback(async () => {
    try {
      setCAs((await api<{ cas: TrustedCA[] }>("GET", "/api/v1/settings/cas")).cas);
    } catch (err) {
      setError(errorText(err));
    }
  }, []);
  useEffect(() => {
    if (canEdit) void load();
  }, [canEdit, load]);

  const add = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setField(undefined);
    try {
      setCAs((await api<{ cas: TrustedCA[] }>("POST", "/api/v1/settings/cas", { pem })).cas);
      setPem("");
    } catch (err) {
      if (err instanceof ApiError) setField(err.field);
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const remove = async (id: string) => {
    try {
      await api("DELETE", `/api/v1/settings/cas/${encodeURIComponent(id)}`);
      await load();
    } catch (err) {
      setError(errorText(err));
    }
  };
  const date = (s: number) => new Date(s * 1000).toLocaleDateString(locale, { day: "numeric", month: "short", year: "numeric" });

  return (
    <section className="card" aria-labelledby="h-cas" id="trusted-cas">
      <div style={{ padding: "18px 20px 6px" }}>
        <h2 id="h-cas" className="section-title">
          {t("cas.title")}
        </h2>
        <p className="muted" style={{ margin: "4px 0 0", fontSize: 13, maxWidth: 720 }}>
          {t("cas.body")}
        </p>
      </div>
      {!canEdit ? (
        <p className="muted" style={{ padding: "8px 20px 18px", margin: 0, fontSize: 13 }}>
          {t("cas.loginFirst")}
        </p>
      ) : (
        <div className="stack" style={{ padding: "8px 20px 20px", gap: 14 }}>
          {cas && cas.length > 0 && (
            <ul className="ca-list">
              {cas.map((c) => (
                <li key={c.id}>
                  <div style={{ minWidth: 0 }}>
                    <strong>{c.subject}</strong>
                    <span className="muted">
                      {c.selfSigned ? t("cas.root") : t("cas.issuedBy", { issuer: c.issuer })} · {t("cas.expires", { date: date(c.notAfter) })}
                    </span>
                    <span className="mono ca-fp">{c.id}</span>
                  </div>
                  <button type="button" className="icon-btn" onClick={() => void remove(c.id)} aria-label={t("cas.remove", { name: c.subject })} title={t("cas.remove", { name: c.subject })}>
                    <TrashIcon size={16} />
                  </button>
                </li>
              ))}
            </ul>
          )}
          {cas && cas.length === 0 && (
            <p className="muted" style={{ margin: 0, fontSize: 13 }}>
              {t("cas.none")}
            </p>
          )}
          <form className="stack" onSubmit={add}>
            <label htmlFor="ca-pem">{t("cas.paste")}</label>
            <textarea
              id="ca-pem"
              className="input num"
              rows={5}
              value={pem}
              onChange={(e) => setPem(e.target.value)}
              placeholder={"-----BEGIN CERTIFICATE-----\n…\n-----END CERTIFICATE-----"}
              spellCheck={false}
              aria-describedby="ca-pem-help"
              aria-invalid={field === "pem" || undefined}
              style={{ fontSize: 12 }}
            />
            <small id="ca-pem-help">{t("cas.pasteHelp")}</small>
            {error && <FormError message={error} />}
            <div>
              <button type="submit" className="btn btn-primary" disabled={busy || pem.trim() === ""}>
                {busy ? t("cas.adding") : t("cas.add")}
              </button>
            </div>
          </form>
        </div>
      )}
    </section>
  );
}
