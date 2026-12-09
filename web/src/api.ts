import { useEffect, useRef, useState } from "react";

export interface HostInfo {
  hostname: string;
  os: string;
  platform: string;
  platformVersion: string;
  kernel: string;
  arch: string;
  cpus: number;
  memTotalBytes: number;
  bootTime: number;
  agentVersion: string;
  /** Empty for agents, or the integration type that reports this host. */
  source?: string;
}

/** A VM or container reported by an integration, running on a host. */
export interface Guest {
  id: string;
  nativeId: string;
  kind: "vm" | "lxc" | string;
  name: string;
  node: string;
  status: string;
  source: string;
  instance: string;
  cpus: number;
  cpuPercent: number;
  memUsedBytes: number;
  memTotalBytes: number;
  diskUsedBytes: number;
  diskTotalBytes: number;
  netRxBitsPerSec: number;
  netTxBitsPerSec: number;
  uptimeSeconds: number;
  tags?: string[];
}

/** An availability check from an integration such as Uptime Kuma. */
export interface Monitor {
  id: string;
  name: string;
  type: string;
  target: string;
  status: "up" | "down" | "pending" | "maintenance" | string;
  responseMs?: number;
  certDays?: number;
  certValid?: boolean;
  source: string;
  instance: string;
}

/** A Docker container from an integration such as Portainer. */
export interface Container {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  health?: "healthy" | "unhealthy" | "starting" | string;
  stack?: string;
  environment: string;
  created: number;
  cpuPercent?: number;
  memUsedBytes?: number;
  memLimitBytes?: number;
  source: string;
  instance: string;
}

export interface TopEntry {
  name: string;
  count: number;
}

/** DNS filter summary from an integration such as AdGuard Home. */
export interface DNSStats {
  instance: string;
  name: string;
  source: string;
  version?: string;
  protection: boolean;
  queries: number;
  blocked: number;
  avgMs: number;
  hourlyQueries: number[] | null;
  hourlyBlocked: number[] | null;
  periodHours: number;
  topBlocked: TopEntry[];
  topQueried: TopEntry[];
  topClients: TopEntry[];
  updated: number;
}

export interface StorageVolume {
  id: string;
  name: string;
  /** "normal" when healthy. */
  status: string;
  fs?: string;
  raid?: string;
  usedBytes: number;
  totalBytes: number;
}

export interface StorageDisk {
  id: string;
  name: string;
  model?: string;
  /** "normal" when healthy. */
  status: string;
  smart?: string;
  tempC?: number;
  sizeBytes: number;
}

/** Volumes and disks of a NAS (Synology), keyed by host name. */
export interface Storage {
  host: string;
  instance: string;
  source: string;
  volumes: StorageVolume[];
  disks: StorageDisk[];
}

/** One playback on a media server. */
export interface MediaStream {
  id: string;
  user: string;
  title: string;
  subtitle?: string;
  type: "movie" | "episode" | "music" | "other";
  device?: string;
  client?: string;
  paused: boolean;
  progress: number;
  transcode: boolean;
  kbps?: number;
}

export interface MediaLibrary {
  name?: string;
  type: string;
  count: number;
}

export interface MediaQueueItem {
  title: string;
  status: string;
  progress: number;
  timeLeft?: string;
  problem?: string;
}

export interface MediaUpcoming {
  title: string;
  subtitle?: string;
  at: number;
  hasFile: boolean;
}

export interface MediaTransfer {
  downBps: number;
  upBps: number;
  downloading: number;
  seeding: number;
  paused: number;
  errored: number;
  total: number;
}

export interface MediaTorrent {
  name: string;
  state: string;
  progress: number;
  downBps: number;
  upBps: number;
  eta?: number;
  size: number;
}

/** A media server, an *arr app or a download client; only its kind's fields are set. */
export interface Media {
  instance: string;
  name: string;
  source: string;
  kind: "server" | "arr" | "downloads";
  app: string;
  version?: string;
  streams?: MediaStream[];
  libraries?: MediaLibrary[];
  queue?: MediaQueueItem[];
  upcoming?: MediaUpcoming[];
  missing?: number;
  health?: { level: string; message: string }[];
  transfer?: MediaTransfer;
  torrents?: MediaTorrent[];
  updated: number;
}

/** One reading a widget can show: a Home Assistant entity or a JSON field. */
export interface Value {
  key: string;
  label: string;
  value: string;
  number?: number;
  unit?: string;
  /** Home Assistant domain (sensor, light...) or "json". */
  kind?: string;
  deviceClass?: string;
  /** "on", "off" or "unavailable" for readings with that meaning. */
  state?: "on" | "off" | "unavailable";
  changed?: number;
}

/** The values one integration instance reports. */
export interface ValueSet {
  instance: string;
  name: string;
  source: string;
  values: Value[];
  updated: number;
}

/** A backend of a reverse proxy route; status is empty when the proxy does not check it. */
export interface ProxyUpstream {
  address: string;
  status?: "up" | "down";
}

/** The certificate a route serves. */
export interface ProxyCert {
  name?: string;
  issuer?: string;
  /** Unix seconds; absent when unknown. */
  notAfter?: number;
  /** False when it does not verify for the host; absent when not checked. */
  valid?: boolean;
  /** Why it is not valid; "untrusted" means a CA Orbitale does not know yet. */
  reason?: "untrusted" | "name" | "expired" | "other";
  error?: string;
}

/** One site or router of a reverse proxy. */
export interface ProxyRoute {
  id: string;
  hosts: string[];
  path?: string;
  kind: "proxy" | "redirect" | "files" | "other";
  upstreams?: ProxyUpstream[];
  target?: string;
  tls: boolean;
  status: "enabled" | "disabled" | "error";
  problem?: string;
  provider?: string;
  cert?: ProxyCert;
}

/** A reverse proxy (Traefik, Caddy, Nginx Proxy Manager) and its routes. */
export interface Proxy {
  instance: string;
  name: string;
  source: string;
  app: string;
  version?: string;
  routes: ProxyRoute[];
  updated: number;
}

/** Everything the server streams; null until the first snapshot. */
export interface LiveData {
  hosts: HostSnapshot[] | null;
  guests: Guest[] | null;
  monitors: Monitor[] | null;
  containers: Container[] | null;
  dns: DNSStats[] | null;
  storage: Storage[] | null;
  media: Media[] | null;
  values: ValueSet[] | null;
  proxies: Proxy[] | null;
  tailnets: Tailnet[] | null;
  photos: PhotoLibrary[] | null;
  status: StreamStatus;
  serverOffset: number;
}

export interface Disk {
  mount: string;
  usedBytes: number;
  totalBytes: number;
  usedPercent: number;
}

export interface HostSnapshot {
  name: string;
  info: HostInfo;
  lastSeen: number;
  online: boolean;
  offlineAfterSeconds?: number;
  /** The source does not report CPU or memory usage (e.g. TrueNAS). */
  noCpu?: boolean;
  noMem?: boolean;
  cpuPercent: number;
  load1: number;
  memUsedBytes: number;
  memUsedPercent: number;
  swapUsedBytes: number;
  netRxBitsPerSec: number;
  netTxBitsPerSec: number;
  tempMaxCelsius?: number;
  uptimeSeconds: number;
  containersRunning?: number;
  disks: Disk[];
}

export interface Point {
  t: number;
  v: number;
  min: number;
  max: number;
}

export interface Series {
  host: string;
  metric: string;
  labels?: Record<string, string>;
  points: Point[] | null;
}

export interface SeriesResponse {
  from: number;
  to: number;
  resolution: "raw" | "1m" | "1h";
  series: Series[];
}

export type RangeKey = "1h" | "6h" | "24h" | "7d" | "30d";
export const RANGES: RangeKey[] = ["1h", "6h", "24h", "7d", "30d"];

export async function fetchSeries(metric: string, range: RangeKey, host?: string, signal?: AbortSignal, labels?: Record<string, string>): Promise<SeriesResponse> {
  const q = new URLSearchParams({ metric, range });
  if (host) q.set("host", host);
  for (const [k, v] of Object.entries(labels ?? {})) q.set(`label.${k}`, v);
  const res = await fetch(`/api/v1/series?${q.toString()}`, { signal });
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    throw new Error(body.error ?? `HTTP ${res.status}`);
  }
  return (await res.json()) as SeriesResponse;
}

/** One machine of a tailnet. Times are unix seconds; keyExpires is absent when expiry is disabled. */
export interface TailnetDevice {
  name: string;
  fqdn?: string;
  os?: string;
  user?: string;
  addresses?: string[];
  tags?: string[];
  online: boolean;
  lastSeen?: number;
  keyExpires?: number;
  clientVersion?: string;
  updateAvailable?: boolean;
}

/** A mesh VPN (Tailscale) and its devices. */
export interface Tailnet {
  instance: string;
  name: string;
  source: string;
  devices: TailnetDevice[];
  updated: number;
}

/** A photo server (Immich). Sizes are bytes; quota is absent when unlimited. */
export interface PhotoLibrary {
  instance: string;
  name: string;
  source: string;
  version?: string;
  latestVersion?: string;
  photos: number;
  videos: number;
  usage: number;
  usagePhotos?: number;
  usageVideos?: number;
  disk?: { size: number; used: number; free: number };
  users: { name: string; photos: number; videos: number; usage: number; quota?: number }[];
  jobs: { name: string; active: number; waiting: number; delayed?: number; failed: number; paused?: boolean }[];
  updated: number;
}

/** One speed test, read from Speedtest Tracker on demand. Speeds in Mbit/s, times in ms. */
export interface SpeedtestPoint {
  t: number;
  download?: number;
  upload?: number;
  ping?: number;
  jitter?: number;
  failed?: boolean;
  unhealthy?: boolean;
  server?: string;
}

export interface SpeedtestHistory {
  instance: string;
  from: number;
  to: number;
  /** The service cannot list past results (old version or no API token). */
  unsupported?: boolean;
  points: SpeedtestPoint[];
}

/** Polls the speed tests of one instance; tests run every few minutes at most, so once a minute is enough. */
export function useSpeedtestHistory(instance: string, range: RangeKey): { data: SpeedtestHistory | null; error: string | null } {
  const [data, setData] = useState<SpeedtestHistory | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ctrl = new AbortController();
    let timer = 0;
    const load = async () => {
      try {
        const res = await fetch(`/api/v1/speedtest/${encodeURIComponent(instance)}?range=${range}`, { signal: ctrl.signal });
        if (!res.ok) {
          const body = (await res.json().catch(() => ({}))) as { error?: string };
          throw new Error(body.error ?? `HTTP ${res.status}`);
        }
        setData((await res.json()) as SpeedtestHistory);
        setError(null);
      } catch (err) {
        if (!ctrl.signal.aborted) setError(err instanceof TypeError ? NETWORK_ERROR : err instanceof Error ? err.message : String(err));
      } finally {
        if (!ctrl.signal.aborted) timer = window.setTimeout(load, 60_000);
      }
    };
    setData(null);
    setError(null);
    void load();
    return () => {
      ctrl.abort();
      window.clearTimeout(timer);
    };
  }, [instance, range]);
  return { data, error };
}

/** Stands for "fetch failed" in load errors; the UI translates it. */
export const NETWORK_ERROR = "network";

export type StreamStatus = "connecting" | "live" | "reconnecting";

/**
 * Subscribes to the server's event stream. The first event is a full
 * snapshot; later events update one host. EventSource reconnects on its own,
 * and every reconnect starts with a fresh snapshot.
 */
export function useLiveHosts(): LiveData {
  const [hosts, setHosts] = useState<HostSnapshot[] | null>(null);
  const [guests, setGuests] = useState<Guest[] | null>(null);
  const [monitors, setMonitors] = useState<Monitor[] | null>(null);
  const [containers, setContainers] = useState<Container[] | null>(null);
  const [dns, setDNS] = useState<DNSStats[] | null>(null);
  const [storage, setStorage] = useState<Storage[] | null>(null);
  const [media, setMedia] = useState<Media[] | null>(null);
  const [values, setValues] = useState<ValueSet[] | null>(null);
  const [proxies, setProxies] = useState<Proxy[] | null>(null);
  const [tailnets, setTailnets] = useState<Tailnet[] | null>(null);
  const [photos, setPhotos] = useState<PhotoLibrary[] | null>(null);
  const [status, setStatus] = useState<StreamStatus>("connecting");
  const [serverOffset, setServerOffset] = useState(0);
  const map = useRef(new Map<string, HostSnapshot>());

  useEffect(() => {
    const es = new EventSource("/api/v1/stream");
    const publish = () => setHosts([...map.current.values()].sort((a, b) => a.name.localeCompare(b.name)));

    es.addEventListener("snapshot", (e) => {
      const data = JSON.parse((e as MessageEvent<string>).data) as {
        hosts: HostSnapshot[];
        guests?: Guest[];
        monitors?: Monitor[];
        containers?: Container[];
        dns?: DNSStats[];
        storage?: Storage[];
        media?: Media[];
        values?: ValueSet[];
        proxies?: Proxy[];
        tailnets?: Tailnet[];
        photos?: PhotoLibrary[];
        serverTime: number;
      };
      map.current = new Map(data.hosts.map((h) => [h.name, h]));
      setGuests(data.guests ?? []);
      setMonitors(data.monitors ?? []);
      setContainers(data.containers ?? []);
      setDNS(data.dns ?? []);
      setStorage(data.storage ?? []);
      setMedia(data.media ?? []);
      setValues(data.values ?? []);
      setProxies(data.proxies ?? []);
      setTailnets(data.tailnets ?? []);
      setPhotos(data.photos ?? []);
      setServerOffset(data.serverTime - Date.now() / 1000);
      setStatus("live");
      publish();
    });
    es.addEventListener("host", (e) => {
      const h = JSON.parse((e as MessageEvent<string>).data) as HostSnapshot;
      map.current.set(h.name, h);
      publish();
    });
    es.addEventListener("hostRemoved", (e) => {
      map.current.delete((JSON.parse((e as MessageEvent<string>).data) as { name: string }).name);
      publish();
    });
    es.addEventListener("guests", (e) => {
      setGuests((JSON.parse((e as MessageEvent<string>).data) as { guests: Guest[] }).guests);
    });
    es.addEventListener("monitors", (e) => {
      setMonitors((JSON.parse((e as MessageEvent<string>).data) as { monitors: Monitor[] }).monitors);
    });
    es.addEventListener("containers", (e) => {
      setContainers((JSON.parse((e as MessageEvent<string>).data) as { containers: Container[] }).containers);
    });
    es.addEventListener("dns", (e) => {
      setDNS((JSON.parse((e as MessageEvent<string>).data) as { dns: DNSStats[] }).dns);
    });
    es.addEventListener("storage", (e) => {
      setStorage((JSON.parse((e as MessageEvent<string>).data) as { storage: Storage[] }).storage);
    });
    es.addEventListener("media", (e) => {
      setMedia((JSON.parse((e as MessageEvent<string>).data) as { media: Media[] }).media);
    });
    es.addEventListener("values", (e) => {
      setValues((JSON.parse((e as MessageEvent<string>).data) as { values: ValueSet[] }).values);
    });
    es.addEventListener("proxies", (e) => {
      setProxies((JSON.parse((e as MessageEvent<string>).data) as { proxies: Proxy[] }).proxies);
    });
    es.addEventListener("tailnets", (e) => {
      setTailnets((JSON.parse((e as MessageEvent<string>).data) as { tailnets: Tailnet[] }).tailnets);
    });
    es.addEventListener("photos", (e) => {
      setPhotos((JSON.parse((e as MessageEvent<string>).data) as { photos: PhotoLibrary[] }).photos);
    });
    es.addEventListener("integration", () => {
      window.dispatchEvent(new Event("orbitale:integration"));
    });
    // Shared settings changed on another screen: pages listen for these.
    for (const name of ["links", "appearance", "widgets"]) {
      es.addEventListener(name, (e) => {
        window.dispatchEvent(new CustomEvent(`orbitale:${name}`, { detail: JSON.parse((e as MessageEvent<string>).data) as unknown }));
      });
    }
    es.onerror = () => setStatus(es.readyState === EventSource.CLOSED ? "reconnecting" : "reconnecting");
    return () => es.close();
  }, []);

  // Re-evaluate online state when a host stops pushing.
  useEffect(() => {
    const id = window.setInterval(() => {
      const now = Date.now() / 1000 + serverOffset;
      let changed = false;
      for (const h of map.current.values()) {
        const online = now - h.lastSeen <= (h.offlineAfterSeconds ?? 35);
        if (online !== h.online) {
          map.current.set(h.name, { ...h, online });
          changed = true;
        }
      }
      if (changed) setHosts([...map.current.values()].sort((a, b) => a.name.localeCompare(b.name)));
    }, 5000);
    return () => window.clearInterval(id);
  }, [serverOffset]);

  return { hosts, guests, monitors, containers, dns, storage, media, values, proxies, tailnets, photos, status, serverOffset };
}

/** Polls a metric for a range, refreshing at a rate that fits the range. */
export function useSeries(metric: string, range: RangeKey, host?: string, labels?: Record<string, string>): { data: SeriesResponse | null; error: string | null } {
  const labelKey = labels ? JSON.stringify(labels) : "";
  const [data, setData] = useState<SeriesResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const ctrl = new AbortController();
    const refreshMs = range === "1h" ? 10_000 : range === "6h" ? 30_000 : 60_000;
    let timer = 0;
    const load = async () => {
      try {
        setData(await fetchSeries(metric, range, host, ctrl.signal, labelKey ? (JSON.parse(labelKey) as Record<string, string>) : undefined));
        setError(null);
      } catch (err) {
        if (!ctrl.signal.aborted) setError(err instanceof TypeError ? NETWORK_ERROR : err instanceof Error ? err.message : String(err));
      } finally {
        if (!ctrl.signal.aborted) timer = window.setTimeout(load, refreshMs);
      }
    };
    setData(null);
    void load();
    return () => {
      ctrl.abort();
      window.clearTimeout(timer);
    };
  }, [metric, range, host, labelKey]);

  return { data, error };
}

function median(xs: number[]): number {
  if (xs.length === 0) return 0;
  const v = [...xs].sort((a, b) => a - b);
  return v[Math.floor(v.length / 2)]!;
}

/**
 * Folds every series of a response into one. Hosts poll at their own times,
 * so points are first put on a shared grid as wide as the slowest series'
 * step, each series keeping its last value for a few steps; grouping by exact
 * timestamps instead would mix one host per point and draw a sawtooth.
 */
export function combineSeries(res: SeriesResponse | null, how: "avg" | "sum" | "max"): Point[] {
  if (!res) return [];
  const series = res.series.map((s) => [...(s.points ?? [])].sort((a, b) => a.t - b.t)).filter((p) => p.length > 0);
  if (series.length === 0) return [];
  const step = Math.max(10, ...series.map((pts) => median(pts.slice(1).map((p, i) => p.t - pts[i]!.t))));
  const from = Math.min(...series.map((pts) => pts[0]!.t));
  const to = Math.max(...series.map((pts) => pts[pts.length - 1]!.t));
  const bucket = (t: number) => Math.floor((t - from) / step);
  const n = bucket(to) + 1;
  const cols = series.map((pts) => {
    const col: (number | null)[] = new Array<number | null>(n).fill(null);
    for (const p of pts) col[bucket(p.t)] = p.v;
    // Carry the last value over short holes, so a host that polls a little
    // later than the bucket edge still counts.
    for (let i = 1, last = -1; i < n; i++) {
      if (col[i - 1] != null) last = i - 1;
      if (col[i] == null && last >= 0 && i - last <= 3) col[i] = col[last]!;
    }
    return col;
  });
  const out: Point[] = [];
  for (let i = 0; i < n; i++) {
    const vs = cols.map((c) => c[i]).filter((v): v is number => v != null);
    if (vs.length === 0) continue;
    const v = how === "sum" ? vs.reduce((a, x) => a + x, 0) : how === "max" ? Math.max(...vs) : vs.reduce((a, x) => a + x, 0) / vs.length;
    out.push({ t: from + i * step, v, min: v, max: v });
  }
  return out;
}

/** Sums every series of a response into one. */
export function sumByTime(res: SeriesResponse | null): Point[] {
  return combineSeries(res, "sum");
}

/** Averages every series of a response into one. */
export function avgByTime(res: SeriesResponse | null): Point[] {
  return combineSeries(res, "avg");
}

/**
 * One series per host: label series of the same host (network interfaces,
 * sensors) are combined with fn, aligned on timestamps.
 */
export function combineByHost(res: SeriesResponse | null, fn: "sum" | "max" = "sum"): { host: string; points: Point[] }[] {
  if (!res) return [];
  const byHost = new Map<string, Map<number, number>>();
  for (const s of res.series) {
    const acc = byHost.get(s.host) ?? new Map<number, number>();
    for (const p of s.points ?? []) {
      const prev = acc.get(p.t);
      acc.set(p.t, prev === undefined ? p.v : fn === "sum" ? prev + p.v : Math.max(prev, p.v));
    }
    byHost.set(s.host, acc);
  }
  return [...byHost.entries()]
    .sort((a, b) => a[0].localeCompare(b[0]))
    .map(([host, acc]) => ({
      host,
      points: [...acc.entries()].sort((a, b) => a[0] - b[0]).map(([t, v]) => ({ t, v, min: v, max: v })),
    }))
    .filter((s) => s.points.length > 0);
}

/** Error from an API call, with the field to fix when the server names one. */
export class ApiError extends Error {
  constructor(
    message: string,
    /** HTTP status, or 0 when the server could not be reached. */
    readonly status: number,
    readonly field?: string,
    /** Why the field is not valid, e.g. "required"; set with field. */
    readonly reason?: string,
  ) {
    super(message);
  }
}

/** JSON request helper for the admin API. */
export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "same-origin",
    });
  } catch (err) {
    throw new ApiError(err instanceof Error ? err.message : String(err), 0);
  }
  if (res.status === 204) return undefined as T;
  const data = (await res.json().catch(() => ({}))) as { error?: string; field?: string; reason?: string };
  if (!res.ok) throw new ApiError(data.error ?? `HTTP ${res.status}`, res.status, data.field, data.reason);
  return data as T;
}
