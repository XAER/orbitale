import type { Guest, HostSnapshot, RangeKey, StreamStatus } from "./api";

/** Live state shared by every page. */
export interface Lab {
  hosts: HostSnapshot[] | null;
  /** VMs and containers from integrations; null until the first snapshot. */
  guests: Guest[] | null;
  status: StreamStatus;
  /** Current server time in seconds. */
  now: number;
  /** Stable colour per host name. */
  colors: Map<string, string>;
  palette: string[];
  range: RangeKey;
  setRange: (r: RangeKey) => void;
}
