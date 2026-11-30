import { useCallback, useEffect, useId, useState, type FormEvent, type ReactNode } from "react";
import { api, ApiError } from "../api";
import { AlertIcon, CheckIcon, PlugIcon } from "../components/Icons";
import { PageHeader } from "../components/Page";
import { useDuration, useT, type MessageKey } from "../i18n";

// ---------- API types ----------

interface AuthStatus {
  enabled: boolean;
  setupRequired?: boolean;
  authenticated?: boolean;
}

type FieldType = "string" | "url" | "secret" | "bool" | "hidden";

interface FieldDef {
  key: string;
  type: FieldType;
  required?: boolean;
  default?: unknown;
  placeholder?: string;
}

interface TypeDef {
  type: string;
  name: string;
  fields: FieldDef[];
  defaultIntervalSeconds: number;
}

type State = "pending" | "ok" | "error" | "untrusted_cert" | "disabled";

interface Integration {
  id: string;
  type: string;
  name: string;
  settings: Record<string, unknown>;
  intervalSeconds: number;
  enabled: boolean;
  status: { state: State; error?: string; fingerprint?: string; lastPoll?: number; lastSuccess?: number };
}

interface TestResponse {
  ok: boolean;
  result?: { summary: string; counts?: Record<string, number> };
  error?: string;
  field?: string;
  untrustedCert?: { fingerprint: string; subject: string };
}

const MIN_PASSWORD = 10;

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

// ---------- Auth ----------

function useAuth() {
  const [status, setStatus] = useState<AuthStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const refresh = useCallback(async () => {
    try {
      setStatus(await api<AuthStatus>("GET", "/api/v1/auth"));
      setError(null);
    } catch (err) {
      setError(errorText(err));
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  return { status, error, refresh };
}

function FormError({ message }: { message: string | null }) {
  if (!message) return null;
  return (
    <p role="alert" className="form-error">
      <AlertIcon size={16} />
      {message}
    </p>
  );
}

function SetupForm({ onDone }: { onDone: () => void }) {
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
        <input className="input num" value={code} onChange={(e) => setCode(e.target.value)} autoComplete="one-time-code" required spellCheck={false} style={{ textTransform: "uppercase", maxWidth: 200 }} />
      </label>
      <div className="stack">
        <label htmlFor="setup-pw">{t("auth.password")}</label>
        <input id="setup-pw" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" required minLength={MIN_PASSWORD} aria-describedby="setup-pw-help" />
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

function LoginForm({ onDone }: { onDone: () => void }) {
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

// ---------- List ----------

function StatePill({ state }: { state: State }) {
  const t = useT();
  const kind = state === "ok" ? "online" : state === "disabled" || state === "pending" ? "stopped" : state === "untrusted_cert" ? "warning" : "offline";
  return (
    <span className="pill" data-state={kind}>
      <span aria-hidden="true" className="pill-dot" />
      {t(`integrations.state.${state}` as MessageKey)}
    </span>
  );
}

function IntegrationCard({ item, typeName, onEdit, onChanged }: { item: Integration; typeName: string; onEdit: () => void; onChanged: () => void }) {
  const t = useT();
  const duration = useDuration();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
      onChanged();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const last = item.status.lastSuccess;
  return (
    <article className="card" style={{ padding: 18, display: "flex", flexDirection: "column", gap: 12 }} aria-label={item.name}>
      <header style={{ display: "flex", alignItems: "center", gap: 12, flexWrap: "wrap" }}>
        <span className="type-icon" aria-hidden="true">
          <PlugIcon />
        </span>
        <div style={{ display: "flex", flexDirection: "column", gap: 2, minWidth: 0 }}>
          <h3 style={{ margin: 0, fontSize: 15, fontWeight: 600 }}>{item.name}</h3>
          <span style={{ fontSize: 12, color: "var(--text-muted)" }}>
            {typeName}
            {typeof item.settings.url === "string" && ` · ${item.settings.url}`}
          </span>
        </div>
        <span style={{ marginLeft: "auto" }}>
          <StatePill state={item.status.state} />
        </span>
      </header>
      {item.status.error && item.status.state !== "disabled" && (
        <p className="form-error" style={{ margin: 0 }}>
          <AlertIcon size={16} />
          {item.status.error}
        </p>
      )}
      <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
        <span style={{ fontSize: 12, color: "var(--text-muted)", marginRight: "auto" }}>
          {last ? t("integrations.lastUpdate", { ago: duration(Math.max(0, Date.now() / 1000 - last)) }) : t("integrations.never")} · {t("integrations.every", { n: item.intervalSeconds })}
        </span>
        {confirming ? (
          <>
            <span style={{ fontSize: 13 }}>{t("integrations.confirmDelete")}</span>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => run(() => api("DELETE", `/api/v1/integrations/${encodeURIComponent(item.id)}`))}>
              {t("integrations.delete")}
            </button>
            <button type="button" className="btn" onClick={() => setConfirming(false)}>
              {t("common.cancel")}
            </button>
          </>
        ) : (
          <>
            <button type="button" className="btn" onClick={onEdit}>
              {t("integrations.edit")}
            </button>
            <button type="button" className="btn" disabled={busy} onClick={() => run(() => api("PUT", `/api/v1/integrations/${encodeURIComponent(item.id)}`, { enabled: !item.enabled }))}>
              {item.enabled ? t("integrations.disable") : t("integrations.enable")}
            </button>
            <button type="button" className="btn" onClick={() => setConfirming(true)}>
              {t("integrations.delete")}
            </button>
          </>
        )}
      </div>
      <FormError message={error} />
    </article>
  );
}

// ---------- Wizard ----------

type Values = Record<string, string | boolean>;

function initialValues(def: TypeDef, item?: Integration): { values: Values; savedSecrets: Set<string> } {
  const values: Values = {};
  const savedSecrets = new Set<string>();
  for (const f of def.fields) {
    const v = item?.settings[f.key];
    if (f.type === "secret") {
      values[f.key] = "";
      if (v && typeof v === "object" && (v as { set?: boolean }).set) savedSecrets.add(f.key);
    } else if (f.type === "bool") {
      values[f.key] = typeof v === "boolean" ? v : f.default === true;
    } else {
      values[f.key] = typeof v === "string" ? v : "";
    }
  }
  return { values, savedSecrets };
}

function settingsBody(def: TypeDef, values: Values, savedSecrets: Set<string>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const f of def.fields) {
    const v = values[f.key];
    if (f.type === "secret" && v === "" && savedSecrets.has(f.key)) out[f.key] = { set: true };
    else out[f.key] = v;
  }
  return out;
}

function fieldKey(type: string, key: string, part: "label" | "help"): MessageKey {
  return `integrations.types.${type}.fields.${key}.${part}` as MessageKey;
}

function Field({ type, f, value, onChange, saved, error }: { type: string; f: FieldDef; value: string | boolean; onChange: (v: string | boolean) => void; saved: boolean; error?: string }) {
  const t = useT();
  const id = useId();
  const label = t(fieldKey(type, f.key, "label"));
  const helpRaw = t(fieldKey(type, f.key, "help"));
  const help = saved ? t("integrations.secretSaved") : helpRaw === fieldKey(type, f.key, "help") ? "" : helpRaw;
  const describedBy = [help && `${id}-help`, error && `${id}-err`].filter(Boolean).join(" ") || undefined;

  if (f.type === "bool") {
    return (
      <div className="stack">
        <label className="check">
          <input id={id} type="checkbox" checked={value === true} onChange={(e) => onChange(e.target.checked)} aria-describedby={describedBy} />
          <span>{label}</span>
        </label>
        {help && <small id={`${id}-help`}>{help}</small>}
      </div>
    );
  }
  return (
    <div className="stack">
      <label htmlFor={id}>
        {label}
        {f.required && <span aria-hidden="true"> *</span>}
      </label>
      <input
        id={id}
        className="input"
        type={f.type === "secret" ? "password" : "text"}
        inputMode={f.type === "url" ? "url" : undefined}
        value={String(value)}
        placeholder={saved ? "••••••••" : f.placeholder}
        onChange={(e) => onChange(e.target.value)}
        autoComplete="off"
        spellCheck={false}
        required={f.required && !saved}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
      />
      {help && <small id={`${id}-help`}>{help}</small>}
      {error && (
        <small id={`${id}-err`} className="field-error">
          {error}
        </small>
      )}
    </div>
  );
}

function TestOutcome({ res, onTrust }: { res: TestResponse; onTrust: (fp: string) => void }) {
  const t = useT();
  if (res.ok && res.result) {
    const order = ["nodes", "vms", "containers"];
    const counts = Object.entries(res.result.counts ?? {}).sort(([a], [b]) => (order.indexOf(a) + 1 || 99) - (order.indexOf(b) + 1 || 99));
    return (
      <div className="notice" data-tone="good" role="status">
        <CheckIcon size={16} />
        <div>
          <strong>{t("integrations.testOk", { summary: res.result.summary })}</strong>
          {counts.length > 0 && <div className="muted">{counts.map(([k, n]) => t(`integrations.counts.${k}` as MessageKey, { count: n })).join(" · ")}</div>}
        </div>
      </div>
    );
  }
  if (res.untrustedCert) {
    return (
      <div className="notice" data-tone="warning" role="alert">
        <AlertIcon size={16} />
        <div style={{ display: "flex", flexDirection: "column", gap: 8, minWidth: 0 }}>
          <strong>{t("integrations.trustTitle")}</strong>
          <span className="muted">{t("integrations.trustBody")}</span>
          <dl className="kv">
            <dt>{t("integrations.fingerprint")}</dt>
            <dd className="num" style={{ wordBreak: "break-all" }}>
              {res.untrustedCert.fingerprint}
            </dd>
            {res.untrustedCert.subject && (
              <>
                <dt>{t("integrations.subject")}</dt>
                <dd className="num">{res.untrustedCert.subject}</dd>
              </>
            )}
          </dl>
          <div>
            <button type="button" className="btn btn-primary" onClick={() => onTrust(res.untrustedCert!.fingerprint)}>
              {t("integrations.trust")}
            </button>
          </div>
        </div>
      </div>
    );
  }
  return <FormError message={res.error ?? t("integrations.testFailed")} />;
}

function Wizard({ types, item, onDone, onCancel }: { types: TypeDef[]; item?: Integration; onDone: () => void; onCancel: () => void }) {
  const t = useT();
  const [typeName, setTypeName] = useState<string | null>(item?.type ?? (types.length === 1 ? types[0]!.type : null));
  const def = types.find((d) => d.type === typeName);
  if (!def) {
    return (
      <section className="card form-card" aria-labelledby="h-type">
        <Stepper step={0} />
        <h2 id="h-type" className="section-title">
          {t("integrations.chooseType")}
        </h2>
        <div className="grid-types">
          {types.map((d) => (
            <button key={d.type} type="button" className="type-card" onClick={() => setTypeName(d.type)}>
              <strong>{d.name}</strong>
              <span className="muted">{t(`integrations.types.${d.type}.description` as MessageKey)}</span>
            </button>
          ))}
        </div>
        <div>
          <button type="button" className="btn" onClick={onCancel}>
            {t("common.cancel")}
          </button>
        </div>
      </section>
    );
  }
  return <ConnectForm key={def.type} def={def} item={item} onDone={onDone} onCancel={onCancel} onBack={!item && types.length > 1 ? () => setTypeName(null) : undefined} />;
}

function Stepper({ step }: { step: number }) {
  const t = useT();
  const steps: MessageKey[] = ["integrations.stepType", "integrations.stepConnect", "integrations.stepSave"];
  return (
    <ol className="stepper" aria-label={t("integrations.steps")}>
      {steps.map((s, i) => (
        <li key={s} data-state={i < step ? "done" : i === step ? "current" : "todo"} aria-current={i === step ? "step" : undefined}>
          <span className="num">{i + 1}</span>
          {t(s)}
        </li>
      ))}
    </ol>
  );
}

function ConnectForm({ def, item, onDone, onCancel, onBack }: { def: TypeDef; item?: Integration; onDone: () => void; onCancel: () => void; onBack?: () => void }) {
  const t = useT();
  const init = initialValues(def, item);
  const [values, setValues] = useState<Values>(init.values);
  const [saved] = useState(init.savedSecrets);
  const [name, setName] = useState(item?.name ?? def.name);
  const [interval, setIntervalS] = useState(String(item?.intervalSeconds ?? def.defaultIntervalSeconds));
  const [test, setTest] = useState<TestResponse | null>(null);
  const [testedValues, setTestedValues] = useState<string | null>(null);
  const [busy, setBusy] = useState<"test" | "save" | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);

  const visible = def.fields.filter((f) => f.type !== "hidden");
  const pinned = typeof values.tls_fingerprint === "string" && values.tls_fingerprint !== "";
  const snapshot = JSON.stringify(values);
  const testedOk = test?.ok === true && testedValues === snapshot;

  const set = (key: string, v: string | boolean) => {
    setValues((prev) => ({ ...prev, [key]: v }));
    setFieldErrors((prev) => {
      const { [key]: _drop, ...rest } = prev;
      return rest;
    });
  };

  const runTest = async (vals: Values) => {
    setBusy("test");
    setError(null);
    setFieldErrors({});
    try {
      const res = await api<TestResponse>("POST", "/api/v1/integrations/test", { id: item?.id, type: def.type, settings: settingsBody(def, vals, saved) });
      setTest(res);
      setTestedValues(JSON.stringify(vals));
      if (!res.ok && res.field) setFieldErrors({ [res.field]: res.error ?? "" });
    } catch (err) {
      setTest(null);
      if (err instanceof ApiError && err.field) setFieldErrors({ [err.field]: err.message });
      else setError(errorText(err));
    } finally {
      setBusy(null);
    }
  };

  const trust = (fp: string) => {
    const next = { ...values, tls_fingerprint: fp, insecure_tls: false };
    setValues(next);
    void runTest(next);
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!item && !testedOk) {
      setError(t("integrations.testFirst"));
      return;
    }
    setBusy("save");
    setError(null);
    try {
      const body = { type: def.type, name, intervalSeconds: Number(interval) || def.defaultIntervalSeconds, settings: settingsBody(def, values, saved) };
      if (item) await api("PUT", `/api/v1/integrations/${encodeURIComponent(item.id)}`, body);
      else await api("POST", "/api/v1/integrations", body);
      onDone();
    } catch (err) {
      if (err instanceof ApiError && err.field) setFieldErrors({ [err.field]: err.message });
      else setError(errorText(err));
    } finally {
      setBusy(null);
    }
  };

  const help = t(`integrations.types.${def.type}.help` as MessageKey);
  return (
    <form className="card form-card" onSubmit={save} aria-labelledby="h-connect" noValidate>
      <Stepper step={testedOk ? 2 : 1} />
      <div>
        <h2 id="h-connect" className="section-title">
          {item ? t("integrations.editTitle", { name: item.name }) : def.name}
        </h2>
        {!help.startsWith("integrations.") && <p className="muted" style={{ marginBottom: 0 }}>{help}</p>}
      </div>

      <fieldset className="stack-lg">
        <legend className="visually-hidden">{t("integrations.stepConnect")}</legend>
        {visible.map((f) => (
          <Field key={f.key} type={def.type} f={f} value={values[f.key] ?? ""} onChange={(v) => set(f.key, v)} saved={saved.has(f.key) && values[f.key] === ""} error={fieldErrors[f.key]} />
        ))}
        {pinned && (
          <div className="stack">
            <span className="field-label">{t(fieldKey(def.type, "tls_fingerprint", "label"))}</span>
            <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
              <code className="num" style={{ fontSize: 12, wordBreak: "break-all" }}>
                {String(values.tls_fingerprint)}
              </code>
              <button type="button" className="btn" onClick={() => set("tls_fingerprint", "")}>
                {t("integrations.unpin")}
              </button>
            </div>
          </div>
        )}
        <div>
          <button type="button" className="btn" onClick={() => void runTest(values)} disabled={busy !== null}>
            {busy === "test" ? t("integrations.testing") : t("integrations.test")}
          </button>
        </div>
        <div aria-live="polite">{test && testedValues === snapshot && <TestOutcome res={test} onTrust={trust} />}</div>
      </fieldset>

      <fieldset className="stack-lg" disabled={!item && !testedOk}>
        <legend className="visually-hidden">{t("integrations.stepSave")}</legend>
        <div className="form-row">
          <label className="stack" style={{ flex: "1 1 240px" }}>
            <span>{t("integrations.name")}</span>
            <input className="input" value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
          </label>
          <div className="stack" style={{ flex: "0 1 160px" }}>
            <label htmlFor="int-interval">{t("integrations.interval")}</label>
            <input id="int-interval" className="input num" type="number" min={5} max={3600} value={interval} onChange={(e) => setIntervalS(e.target.value)} aria-invalid={fieldErrors.intervalSeconds ? true : undefined} aria-describedby={fieldErrors.intervalSeconds ? "int-interval-err" : undefined} />
            {fieldErrors.intervalSeconds && (
              <small id="int-interval-err" className="field-error">
                {fieldErrors.intervalSeconds}
              </small>
            )}
          </div>
        </div>
      </fieldset>

      <FormError message={error} />
      <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
        <button type="submit" className="btn btn-primary" disabled={busy !== null || (!item && !testedOk)}>
          {busy === "save" ? t("integrations.saving") : t("integrations.save")}
        </button>
        {onBack && (
          <button type="button" className="btn" onClick={onBack}>
            {t("common.back")}
          </button>
        )}
        <button type="button" className="btn" onClick={onCancel}>
          {t("common.cancel")}
        </button>
      </div>
    </form>
  );
}

// ---------- Page ----------

function Manager({ onLogout }: { onLogout: () => void }) {
  const t = useT();
  const [types, setTypes] = useState<TypeDef[] | null>(null);
  const [items, setItems] = useState<Integration[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [mode, setMode] = useState<{ kind: "list" } | { kind: "new" } | { kind: "edit"; item: Integration }>({ kind: "list" });

  const load = useCallback(async () => {
    try {
      const [ty, list] = await Promise.all([api<{ types: TypeDef[] }>("GET", "/api/v1/integrations/types"), api<{ integrations: Integration[] }>("GET", "/api/v1/integrations")]);
      setTypes(ty.types);
      setItems(list.integrations);
      setError(null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) onLogout();
      else setError(errorText(err));
    }
  }, [onLogout]);

  useEffect(() => {
    void load();
    // Status changes arrive on the live stream; refetch, at most every 2 s.
    let timer = 0;
    const on = () => {
      if (!timer) timer = window.setTimeout(() => ((timer = 0), void load()), 2000);
    };
    window.addEventListener("orbitale:integration", on);
    return () => {
      window.removeEventListener("orbitale:integration", on);
      window.clearTimeout(timer);
    };
  }, [load]);

  const logout = async () => {
    await api("POST", "/api/v1/auth/logout").catch(() => undefined);
    onLogout();
  };

  const header = (children?: ReactNode) => (
    <PageHeader title={t("integrations.title")} subtitle={t("integrations.subtitle")}>
      {children}
      <button type="button" className="btn" onClick={() => void logout()}>
        {t("auth.logout")}
      </button>
    </PageHeader>
  );

  if (error) {
    return (
      <>
        {header()}
        <FormError message={t("common.loadError", { message: error })} />
      </>
    );
  }
  if (!types || !items) {
    return (
      <>
        {header()}
        <div className="card skeleton" style={{ height: 160 }} />
      </>
    );
  }
  const done = () => {
    setMode({ kind: "list" });
    void load();
  };
  if (mode.kind !== "list") {
    return (
      <>
        {header()}
        <Wizard types={types} item={mode.kind === "edit" ? mode.item : undefined} onDone={done} onCancel={() => setMode({ kind: "list" })} />
      </>
    );
  }
  return (
    <>
      {header(
        <button type="button" className="btn btn-primary" onClick={() => setMode({ kind: "new" })}>
          + {t("integrations.add")}
        </button>,
      )}
      {items.length === 0 ? (
        <section className="card form-card">
          <span className="type-icon" aria-hidden="true">
            <PlugIcon />
          </span>
          <h2 className="section-title">{t("integrations.emptyTitle")}</h2>
          <p className="muted" style={{ margin: 0 }}>
            {t("integrations.emptyBody")}
          </p>
          <div>
            <button type="button" className="btn btn-primary" onClick={() => setMode({ kind: "new" })}>
              {t("integrations.add")}
            </button>
          </div>
        </section>
      ) : (
        <div className="grid-integrations">
          {items.map((it) => (
            <IntegrationCard key={it.id} item={it} typeName={types.find((d) => d.type === it.type)?.name ?? it.type} onEdit={() => setMode({ kind: "edit", item: it })} onChanged={() => void load()} />
          ))}
        </div>
      )}
    </>
  );
}

export function Integrations() {
  const t = useT();
  const { status, error, refresh } = useAuth();
  const plain = (body: ReactNode) => (
    <>
      <PageHeader title={t("integrations.title")} subtitle={t("integrations.subtitle")} />
      {body}
    </>
  );
  if (error) return plain(<FormError message={t("common.loadError", { message: error })} />);
  if (!status) return plain(<div className="card skeleton" style={{ height: 160 }} />);
  if (!status.enabled) return plain(<p className="muted">{t("auth.disabled")}</p>);
  if (status.setupRequired) return plain(<SetupForm onDone={() => void refresh()} />);
  if (!status.authenticated) return plain(<LoginForm onDone={() => void refresh()} />);
  return <Manager onLogout={() => void refresh()} />;
}
