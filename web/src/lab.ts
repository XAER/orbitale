import type { Container, DNSStats, Guest, HostSnapshot, Media, Monitor, PhotoLibrary, Proxy, RangeKey, Storage, StreamStatus, Tailnet, ValueSet } from "./api";

/** Live state shared by every page. */
export interface Lab {
  hosts: HostSnapshot[] | null;
  /** VMs and containers from integrations; null until the first snapshot. */
  guests: Guest[] | null;
  /** Availability checks (Uptime Kuma). */
  monitors: Monitor[] | null;
  /** Docker containers (Portainer). */
  containers: Container[] | null;
  /** DNS filters (AdGuard Home). */
  dns: DNSStats[] | null;
  /** NAS volumes and disks (Synology). */
  storage: Storage[] | null;
  /** Media servers, *arr apps and download clients. */
  media: Media[] | null;
  /** Single readings from Home Assistant and JSON APIs, for widgets. */
  values: ValueSet[] | null;
  /** Reverse proxies and their routes (Traefik, Caddy, Nginx Proxy Manager). */
  proxies: Proxy[] | null;
  /** Mesh VPNs and their devices (Tailscale). */
  tailnets: Tailnet[] | null;
  /** Photo servers (Immich). */
  photos: PhotoLibrary[] | null;
  status: StreamStatus;
  /** Current server time in seconds. */
  now: number;
  /** Stable colour per host name. */
  colors: Map<string, string>;
  palette: string[];
  range: RangeKey;
  setRange: (r: RangeKey) => void;
}
