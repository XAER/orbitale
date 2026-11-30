import { useEffect, useState, type AnchorHTMLAttributes, type MouseEvent } from "react";

/**
 * A few routes do not need a router library: the server answers every
 * unknown path with index.html, and this follows the History API.
 */
export type Route =
  | { page: "overview" }
  | { page: "hosts" }
  | { page: "host"; name: string }
  | { page: "guest"; id: string }
  | { page: "containers" }
  | { page: "services" }
  | { page: "network" }
  | { page: "media" }
  | { page: "integrations" }
  | { page: "settings" }
  | { page: "notFound" };

export function parseRoute(path: string): Route {
  const parts = path.replace(/\/+$/, "").split("/").filter(Boolean).map(decodeURIComponent);
  if (parts.length === 0) return { page: "overview" };
  const [head, arg] = parts;
  if (head === "hosts" && arg && parts.length === 2) return { page: "host", name: arg };
  // Guest ids contain slashes ("pve-1a2b/vm/101"): the rest of the path is the id.
  if (head === "guests" && parts.length >= 2) return { page: "guest", id: parts.slice(1).join("/") };
  if (parts.length === 1 && (["hosts", "containers", "services", "network", "media", "integrations", "settings"] as const).includes(head as never)) {
    return { page: head as Exclude<Route["page"], "overview" | "host" | "guest" | "notFound"> } as Route;
  }
  return { page: "notFound" };
}

const listeners = new Set<() => void>();

export function navigate(to: string) {
  if (to === window.location.pathname) return;
  window.history.pushState(null, "", to);
  listeners.forEach((l) => l());
}

export function useRoute(): Route {
  const [path, setPath] = useState(() => window.location.pathname);
  useEffect(() => {
    const update = () => setPath(window.location.pathname);
    listeners.add(update);
    window.addEventListener("popstate", update);
    return () => {
      listeners.delete(update);
      window.removeEventListener("popstate", update);
    };
  }, []);
  useEffect(() => {
    // New page: start at the top and move focus to the main heading for screen readers.
    // A #fragment (e.g. /settings#trusted-cas) scrolls to that section instead.
    const target = window.location.hash ? document.getElementById(decodeURIComponent(window.location.hash.slice(1))) : null;
    if (target) {
      requestAnimationFrame(() => target.scrollIntoView({ block: "start" }));
    } else {
      window.scrollTo(0, 0);
    }
    document.getElementById("main")?.focus({ preventScroll: true });
  }, [path]);
  return parseRoute(path);
}

/** An <a> that navigates in place; modified clicks still open a new tab. */
export function Link({ href, onClick, ...rest }: AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) {
  const handle = (e: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e);
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    navigate(href);
  };
  return <a href={href} onClick={handle} {...rest} />;
}

/** Path of a guest's page. Slashes in the id stay readable. */
export function guestHref(id: string): string {
  return `/guests/${id.split("/").map(encodeURIComponent).join("/")}`;
}
