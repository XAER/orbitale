import type { Container, DNSStats, Guest, HostSnapshot, Monitor, RangeKey, Storage, StreamStatus } from "./api";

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
  status: StreamStatus;
  /** Current server time in seconds. */
  now: number;
  /** Stable colour per host name. */
  colors: Map<string, string>;
  palette: string[];
  range: RangeKey;
  setRange: (r: RangeKey) => void;
}
