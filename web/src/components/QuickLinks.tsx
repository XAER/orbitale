import { useCallback, useEffect, useRef, useState, type DragEvent, type FormEvent } from "react";
import { api, ApiError } from "../api";
import { useAuth } from "../auth";
import { useT } from "../i18n";
import { errorText, FormError, LoginForm, SetupForm } from "./Auth";
import { ArrowLeftIcon, ArrowRightIcon, GripIcon, PencilIcon, TrashIcon } from "./Icons";

/** Stable ref callback: focuses an element once, when it mounts. */
const focusOnMount = (el: HTMLElement | null) => el?.focus();

export interface QuickLink {
  id: string;
  title: string;
  url: string;
  hasIcon: boolean;
  iconUrl?: string;
  size?: LinkSize;
  /** Opens in a new tab; by default links open in the same tab. */
  newTab?: boolean;
}

export type LinkSize = "s" | "m" | "l";
const SIZES: LinkSize[] = ["s", "m", "l"];

/** Loads the quick links and follows changes made on other screens. */
function useLinks(): [QuickLink[] | null, string | null, (l: QuickLink[]) => void, () => Promise<void>] {
  const [links, setLinks] = useState<QuickLink[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setLinks((await api<{ links: QuickLink[] }>("GET", "/api/v1/links")).links);
      setError(null);
    } catch (err) {
      setError(errorText(err));
    }
  }, []);
  useEffect(() => {
    void load();
    const on = (e: Event) => setLinks((e as CustomEvent<{ links: QuickLink[] }>).detail.links);
    window.addEventListener("orbitale:links", on);
    return () => window.removeEventListener("orbitale:links", on);
  }, [load]);
  return [links, error, setLinks, load];
}

function hostOf(url: string): string {
  try {
    const u = new URL(url);
    return u.port ? `${u.hostname}:${u.port}` : u.hostname;
  } catch {
    return url;
  }
}

/** Letter tile used when a link has no icon; the hue follows the title. */
function Monogram({ title }: { title: string }) {
  let h = 0;
  for (const c of title) h = (h * 31 + c.charCodeAt(0)) % 360;
  return (
    <span className="link-monogram" aria-hidden="true" style={{ background: `hsl(${h} 55% 45%)` }}>
      {title.trim().slice(0, 1).toUpperCase() || "?"}
    </span>
  );
}

function LinkIcon({ link }: { link: QuickLink }) {
  const [broken, setBroken] = useState(false);
  if (!link.iconUrl || broken) return <Monogram title={link.title} />;
  return <img className="link-icon" src={link.iconUrl} alt="" width={32} height={32} onError={() => setBroken(true)} />;
}

type IconSource = "keep" | "auto" | "dashboard" | "upload" | "none";

function LinkDialog({ link, onClose, onSaved }: { link: QuickLink | null; onClose: () => void; onSaved: (iconError?: string) => void }) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const [title, setTitle] = useState(link?.title ?? "");
  const [url, setUrl] = useState(link?.url ?? "");
  const [source, setSource] = useState<IconSource>(link ? "keep" : "auto");
  const [size, setSize] = useState<LinkSize>(link?.size ?? "m");
  const [newTab, setNewTab] = useState(link?.newTab ?? false);
  const [name, setName] = useState("");
  const [upload, setUpload] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [field, setField] = useState<string | undefined>();

  useEffect(() => {
    ref.current?.showModal();
  }, []);

  const pick = (file: File | undefined) => {
    setError(null);
    if (!file) return;
    if (file.size > 512 * 1024) {
      setError(t("links.tooBig"));
      return;
    }
    const reader = new FileReader();
    reader.onload = () => setUpload(String(reader.result));
    reader.readAsDataURL(file);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setField(undefined);
    try {
      const body = { title, url, size, newTab, icon: { source, name, data: upload ?? "" } };
      const res = link ? await api<{ iconError?: string }>("PUT", `/api/v1/links/${encodeURIComponent(link.id)}`, body) : await api<{ iconError?: string }>("POST", "/api/v1/links", body);
      onSaved(res.iconError);
    } catch (err) {
      if (err instanceof ApiError) setField(err.field);
      setError(errorText(err));
      setBusy(false);
    }
  };

  const sources: IconSource[] = link ? ["keep", "auto", "dashboard", "upload", "none"] : ["auto", "dashboard", "upload", "none"];
  return (
    <dialog ref={ref} className="dialog" aria-labelledby="link-dialog-title" onClose={onClose}>
      <form className="stack-lg" onSubmit={submit} method="dialog">
        <h2 id="link-dialog-title" className="section-title">
          {link ? t("links.editTitle") : t("links.addTitle")}
        </h2>
        <div className="stack">
          <label htmlFor="link-url">{t("links.url")}</label>
          <input
            id="link-url"
            className="input"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://proxmox.homelab.local"
            inputMode="url"
            required
            autoFocus
            spellCheck={false}
            aria-invalid={field === "url" || undefined}
          />
        </div>
        <div className="stack">
          <label htmlFor="link-title">{t("links.title")}</label>
          <input
            id="link-title"
            className="input"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder={hostOf(url) || "Proxmox"}
            maxLength={60}
            aria-describedby="link-title-help"
            aria-invalid={field === "title" || undefined}
          />
          <small id="link-title-help">{t("links.titleHelp")}</small>
        </div>
        <div className="stack">
          <span id="link-size-label" style={{ fontWeight: 500 }}>
            {t("links.size")}
          </span>
          <div role="radiogroup" aria-labelledby="link-size-label" aria-describedby="link-size-help" className="segmented" style={{ justifySelf: "start", alignSelf: "flex-start" }}>
            {SIZES.map((v) => (
              <button key={v} type="button" role="radio" aria-checked={size === v} aria-pressed={size === v} onClick={() => setSize(v)}>
                {t(`links.sizes.${v}`)}
              </button>
            ))}
          </div>
          <small id="link-size-help">{t("links.sizeHelp")}</small>
        </div>
        <div className="stack">
          <span id="link-opens-label" style={{ fontWeight: 500 }}>
            {t("links.opens")}
          </span>
          <div role="radiogroup" aria-labelledby="link-opens-label" aria-describedby="link-opens-help" className="segmented" style={{ justifySelf: "start", alignSelf: "flex-start" }}>
            {[false, true].map((v) => (
              <button key={String(v)} type="button" role="radio" aria-checked={newTab === v} aria-pressed={newTab === v} onClick={() => setNewTab(v)}>
                {v ? t("links.opensNew") : t("links.opensSame")}
              </button>
            ))}
          </div>
          <small id="link-opens-help">{t("links.opensHelp")}</small>
        </div>
        <fieldset className="stack" style={{ border: 0, padding: 0, margin: 0 }}>
          <legend style={{ fontWeight: 500, marginBottom: 6 }}>{t("links.icon")}</legend>
          {sources.map((s) => (
            <label key={s} className="check">
              <input type="radio" name="icon-source" value={s} checked={source === s} onChange={() => setSource(s)} />
              <span>{t(`links.source.${s}`)}</span>
            </label>
          ))}
          {source === "dashboard" && (
            <div className="stack" style={{ marginTop: 6 }}>
              <label htmlFor="link-icon-name">{t("links.iconName")}</label>
              <input
                id="link-icon-name"
                className="input"
                value={name}
                onChange={(e) => setName(e.target.value.toLowerCase())}
                placeholder="proxmox"
                required
                spellCheck={false}
                aria-describedby="link-icon-name-help"
              />
              <small id="link-icon-name-help">
                {t("links.iconNameHelp")}{" "}
                <a href="https://dashboardicons.com" target="_blank" rel="noopener noreferrer">
                  dashboardicons.com
                </a>
              </small>
            </div>
          )}
          {source === "upload" && (
            <div className="stack" style={{ marginTop: 6 }}>
              <label htmlFor="link-icon-file">{t("links.iconFile")}</label>
              <input
                id="link-icon-file"
                type="file"
                accept="image/png,image/svg+xml,image/jpeg,image/webp,image/gif,image/x-icon,.ico"
                onChange={(e) => pick(e.target.files?.[0])}
                required={!upload}
              />
              {upload && <img src={upload} alt="" width={40} height={40} style={{ objectFit: "contain" }} />}
            </div>
          )}
        </fieldset>
        <FormError message={error} />
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? t("integrations.saving") : t("integrations.save")}
          </button>
          <button type="button" className="btn" onClick={() => ref.current?.close()}>
            {t("common.cancel")}
          </button>
        </div>
      </form>
    </dialog>
  );
}

/** Quick links to the lab's services, editable in place by the admin. */
/** Lets Overview replace the empty states of widgets and links with one line. */
export interface SetupProps {
  /** Called with true while the list is empty and not being edited. */
  onEmpty?: (empty: boolean) => void;
  /** Starts editing each time the number changes (0 does nothing). */
  editRequest?: number;
}

export function QuickLinks({ onEmpty, editRequest }: SetupProps = {}) {
  const t = useT();
  const { status, refresh } = useAuth();
  const [links, error, setLinks, reload] = useLinks();
  const [editing, setEditing] = useState(false);
  const empty = links !== null && links.length === 0 && !editing;
  // On Overview the empty state is one shared setup line instead of a card.
  useEffect(() => onEmpty?.(empty), [empty, onEmpty]);
  useEffect(() => {
    if (editRequest) setEditing(true);
  }, [editRequest]);
  const [dialog, setDialog] = useState<{ link: QuickLink | null } | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dragId, setDragId] = useState<string | null>(null);
  const [confirmId, setConfirmId] = useState<string | null>(null);
  const canEdit = status?.authenticated === true;

  const saveOrder = async (next: QuickLink[]) => {
    const prev = links;
    setLinks(next);
    try {
      await api("PUT", "/api/v1/links/order", { ids: next.map((l) => l.id) });
    } catch (err) {
      if (prev) setLinks(prev);
      setNotice(errorText(err));
    }
  };
  const move = (from: number, to: number) => {
    if (!links || to < 0 || to >= links.length || from === to) return;
    const next = [...links];
    const [item] = next.splice(from, 1);
    next.splice(to, 0, item!);
    void saveOrder(next);
  };
  const onDrop = (e: DragEvent, target: string) => {
    e.preventDefault();
    if (!links || !dragId) return;
    move(
      links.findIndex((l) => l.id === dragId),
      links.findIndex((l) => l.id === target),
    );
    setDragId(null);
  };
  const resize = async (l: QuickLink, size: LinkSize) => {
    const prev = links;
    setLinks((links ?? []).map((x) => (x.id === l.id ? { ...x, size } : x)));
    try {
      await api("PUT", `/api/v1/links/${encodeURIComponent(l.id)}`, { title: l.title, url: l.url, size, icon: { source: "keep" } });
    } catch (err) {
      if (prev) setLinks(prev);
      setNotice(errorText(err));
    }
  };
  const remove = async (id: string) => {
    try {
      await api("DELETE", `/api/v1/links/${encodeURIComponent(id)}`);
      setConfirmId(null);
      await reload();
    } catch (err) {
      setNotice(errorText(err));
    }
  };

  if (error) return <FormError message={t("common.loadError", { message: error })} />;
  if (!links) return <div className="card skeleton" style={{ height: 88 }} />;
  if (empty && onEmpty) return null;
  if (empty) {
    return (
      <section className="card links-empty" aria-labelledby="h-links">
        <div>
          <h2 id="h-links" className="section-title">
            {t("links.title_section")}
          </h2>
          <p className="muted" style={{ margin: "4px 0 0", fontSize: 13 }}>
            {t("links.empty")}
          </p>
        </div>
        <button type="button" className="btn" onClick={() => setEditing(true)}>
          + {t("links.add")}
        </button>
      </section>
    );
  }

  return (
    <section aria-labelledby="h-links" className="stack-lg" style={{ gap: 12 }}>
      <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
        <h2 id="h-links" className="section-title">
          {t("links.title_section")}
        </h2>
        <button type="button" className={editing ? "btn btn-primary" : "btn btn-quiet section-edit"} aria-pressed={editing} onClick={() => setEditing(!editing)} style={{ marginLeft: "auto" }}>
          {editing ? t("links.done") : t("links.edit")}
        </button>
      </div>

      {editing && !canEdit ? (
        status?.setupRequired ? (
          <SetupForm onDone={() => void refresh()} />
        ) : (
          <LoginForm onDone={() => void refresh()} />
        )
      ) : (
        <>
          {editing && (
            <p className="muted" style={{ margin: 0, fontSize: 13 }}>
              {t("links.editHint")}
            </p>
          )}
          <ul className="grid-links" data-editing={editing || undefined}>
            {links.map((l, i) => (
              <li
                key={l.id}
                draggable={editing}
                onDragStart={(e) => {
                  setDragId(l.id);
                  e.dataTransfer.effectAllowed = "move";
                }}
                onDragEnd={() => setDragId(null)}
                onDragOver={(e) => editing && e.preventDefault()}
                onDrop={(e) => onDrop(e, l.id)}
                data-dragging={dragId === l.id || undefined}
                data-size={l.size ?? "m"}
              >
                {editing ? (
                  <div className="link-tile" data-edit>
                    <GripIcon size={16} />
                    <LinkIcon link={l} />
                    <span className="link-text">
                      <strong>{l.title}</strong>
                      <span>{hostOf(l.url)}</span>
                    </span>
                    {confirmId === l.id ? (
                      <span className="tile-confirm" role="group" aria-label={t("links.confirmDelete", { name: l.title })} onKeyDown={(e) => e.key === "Escape" && setConfirmId(null)}>
                        <span>{t("links.confirmDelete", { name: l.title })}</span>
                        <button type="button" className="btn btn-danger" onClick={() => void remove(l.id)}>
                          {t("integrations.delete")}
                        </button>
                        <button type="button" className="btn" ref={focusOnMount} onClick={() => setConfirmId(null)}>
                          {t("common.cancel")}
                        </button>
                      </span>
                    ) : (
                      <span className="link-actions">
                        <select
                          className="size-select"
                          value={l.size ?? "m"}
                          onChange={(e) => void resize(l, e.target.value as LinkSize)}
                          aria-label={t("links.sizeOne", { name: l.title })}
                          title={t("links.sizeOne", { name: l.title })}
                        >
                          {SIZES.map((v) => (
                            <option key={v} value={v}>
                              {t(`links.sizes.${v}`)}
                            </option>
                          ))}
                        </select>
                        <button
                          type="button"
                          className="icon-btn"
                          onClick={() => move(i, i - 1)}
                          disabled={i === 0}
                          aria-label={t("links.moveBefore", { name: l.title })}
                          title={t("links.moveBefore", { name: l.title })}
                        >
                          <ArrowLeftIcon size={16} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          onClick={() => move(i, i + 1)}
                          disabled={i === links.length - 1}
                          aria-label={t("links.moveAfter", { name: l.title })}
                          title={t("links.moveAfter", { name: l.title })}
                        >
                          <ArrowRightIcon size={16} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          onClick={() => setDialog({ link: l })}
                          aria-label={t("links.editOne", { name: l.title })}
                          title={t("links.editOne", { name: l.title })}
                        >
                          <PencilIcon size={16} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          onClick={() => setConfirmId(l.id)}
                          aria-label={t("links.deleteOne", { name: l.title })}
                          title={t("links.deleteOne", { name: l.title })}
                        >
                          <TrashIcon size={16} />
                        </button>
                      </span>
                    )}
                  </div>
                ) : (
                  <a
                    className="link-tile"
                    href={l.url}
                    target={l.newTab ? "_blank" : undefined}
                    rel={l.newTab ? "noopener noreferrer" : undefined}
                    title={l.size === "s" ? `${l.title} · ${hostOf(l.url)}` : undefined}
                  >
                    <LinkIcon link={l} />
                    <span className="link-text">
                      <strong>{l.title}</strong>
                      {l.size !== "s" && <span>{hostOf(l.url)}</span>}
                    </span>
                    {l.newTab && <span className="visually-hidden">{t("links.newTab")}</span>}
                  </a>
                )}
              </li>
            ))}
            {editing && (
              <li>
                <button type="button" className="link-tile link-add" onClick={() => setDialog({ link: null })}>
                  + {t("links.add")}
                </button>
              </li>
            )}
          </ul>
        </>
      )}
      <p role="status" className="muted" style={{ margin: 0, fontSize: 13 }}>
        {notice}
      </p>
      {dialog && (
        <LinkDialog
          link={dialog.link}
          onClose={() => setDialog(null)}
          onSaved={(iconError) => {
            setDialog(null);
            setNotice(iconError ? t("links.savedNoIcon", { error: iconError }) : null);
            void reload();
          }}
        />
      )}
    </section>
  );
}
