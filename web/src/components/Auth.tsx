import { useState, type FormEvent, type ReactNode } from "react";
import { api, ApiError, NETWORK_ERROR } from "../api";
import { useAuth } from "../auth";
import { translate, useT } from "../i18n";
import { AlertIcon } from "./Icons";

const MIN_PASSWORD = 10;

/**
 * An error as a sentence with its cause and what to do. Errors the UI
 * knows (no connection, expired session, missing field, server failure)
 * are translated; the rest keep the server's own words.
 */
export function errorText(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 0) return translate("errors.unreachable");
    if (err.status === 401) return translate("errors.session");
    if (err.reason === "required") return translate("errors.required");
    if (err.status >= 500) return translate("errors.server", { message: err.message });
    return err.field && err.reason ? err.reason : err.message;
  }
  if (err instanceof TypeError) return translate("errors.unreachable");
  return err instanceof Error ? err.message : String(err);
}

/** A load error from a hook (useSeries...) with the next step. */
export function loadErrorText(message: string): string {
  return message === NETWORK_ERROR ? translate("errors.unreachable") : translate("common.loadError", { message });
}

export function FormError({ message }: { message: string | null }) {
  if (!message) return null;
  return (
    <p role="alert" className="form-error">
      <AlertIcon size={16} />
      {message}
    </p>
  );
}

export function SetupForm({ onDone }: { onDone: () => void }) {
  const t = useT();
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password.length < MIN_PASSWORD) return setError(t("auth.minLength", { n: MIN_PASSWORD }));
    if (password !== confirm) return setError(t("auth.mismatch"));
    setBusy(true);
    setError(null);
    try {
      await api("POST", "/api/v1/auth/setup", { code, password });
      onDone();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="card form-card" onSubmit={submit} aria-labelledby="h-setup">
      <h2 id="h-setup" className="section-title">
        {t("auth.setupTitle")}
      </h2>
      <p className="muted">{t("auth.setupBody")}</p>
      <label className="stack">
        <span>{t("auth.code")}</span>
        <input
          className="input num"
          value={code}
          onChange={(e) => setCode(e.target.value)}
          autoComplete="one-time-code"
          required
          spellCheck={false}
          style={{ textTransform: "uppercase", maxWidth: 200 }}
        />
      </label>
      <div className="stack">
        <label htmlFor="setup-pw">{t("auth.password")}</label>
        <input
          id="setup-pw"
          className="input"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
          required
          minLength={MIN_PASSWORD}
          aria-describedby="setup-pw-help"
        />
        <small id="setup-pw-help">{t("auth.minLength", { n: MIN_PASSWORD })}</small>
      </div>
      <label className="stack">
        <span>{t("auth.confirm")}</span>
        <input className="input" type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="new-password" required />
      </label>
      <FormError message={error} />
      <div>
        <button className="btn btn-primary" type="submit" disabled={busy}>
          {t("auth.create")}
        </button>
      </div>
    </form>
  );
}

export function LoginForm({ onDone }: { onDone: () => void }) {
  const t = useT();
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await api("POST", "/api/v1/auth/login", { password });
      onDone();
    } catch (err) {
      setError(err instanceof ApiError && err.status === 401 ? t("auth.wrongPassword") : errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="card form-card" onSubmit={submit} aria-labelledby="h-login">
      <h2 id="h-login" className="section-title">
        {t("auth.loginTitle")}
      </h2>
      <p className="muted">{t("auth.loginBody")}</p>
      <label className="stack">
        <span>{t("auth.password")}</span>
        <input className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required autoFocus />
      </label>
      <FormError message={error} />
      <div>
        <button className="btn btn-primary" type="submit" disabled={busy}>
          {t("auth.login")}
        </button>
      </div>
    </form>
  );
}

/**
 * Shows children to a logged-in admin; otherwise the first-run setup or the
 * login form, in place. header renders above either.
 */
export function AdminGate({ header, children }: { header?: ReactNode; children: ReactNode }) {
  const t = useT();
  const { status, error, refresh } = useAuth();
  let body: ReactNode;
  if (error) body = <FormError message={t("common.loadError", { message: error })} />;
  else if (!status) body = <div className="card skeleton" style={{ height: 160 }} />;
  else if (!status.enabled) body = <p className="muted">{t("auth.disabled")}</p>;
  else if (status.setupRequired) body = <SetupForm onDone={() => void refresh()} />;
  else if (!status.authenticated) body = <LoginForm onDone={() => void refresh()} />;
  else return <>{children}</>;
  return (
    <>
      {header}
      {body}
    </>
  );
}
