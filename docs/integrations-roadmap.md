# Integrations roadmap

What Orbitale should read before a public release, grouped by how many
homelabs run it. Every integration only reads, uses the shared API helper
(`internal/integrations/api.go`) and ships with a fake-server test.

## Done

Proxmox VE, Portainer, Uptime Kuma, AdGuard Home, Synology DSM, Pi-hole v6,
Docker (socket, socket proxy or TCP), TrueNAS (25.04+, WebSocket API), Unraid
(7.2+, GraphQL API), and the Media page: Jellyfin (and Emby), Plex, Sonarr,
Radarr, Lidarr, qBittorrent, Transmission.

## Before the first public release

These cover most homelab screenshots on Reddit and in self-hosted forums.

| Integration | What it adds | Where it shows | Auth |
| --- | --- | --- | --- |
| Home Assistant | Chosen entities as widgets (temperatures, switches state, energy) | Widget zone | Long-lived token |
| Traefik / Caddy / Nginx Proxy Manager | Routers and certificates expiry | Services page | API / admin endpoint |
| Generic HTTP JSON | Any value from any JSON API, with a path | Widget zone | Optional header |

## Soon after

| Integration | What it adds |
| --- | --- |
| Immich, Nextcloud, Paperless-ngx | Storage use, item counts, background jobs |
| UniFi Network, OPNsense, pfSense | WAN status, clients, throughput per interface |
| Tailscale | Devices online, last seen, expiring keys |
| Speedtest Tracker | Last result and history |
| Frigate | Cameras online, recent events |
| Forgejo / Gitea | Failed Actions runs, open PRs |
| Prometheus (query) | Any PromQL value as a widget, for users who already run it |
| SNMP | Switches and UPS (battery, load, runtime) |
| NUT (Network UPS Tools) | UPS state, shown as a banner on power loss |

## Framework work that helps every integration

- Integration icons in the catalog (dashboardicons.com, already used by links).
- "Widget from integration": an integration can offer widgets (e.g. Home
  Assistant entity, Jellyfin now playing) next to the built-in ones.
- Alert rules shared by all integrations (banner plus optional notification
  through ntfy, Gotify or a webhook).
- A contributor guide with a template package and fake-server test.

## Known gaps in done integrations

- Docker: no TLS client certificates yet (a daemon with `--tlsverify`); use a
  socket proxy or the mounted socket.
- TrueNAS: no CPU and memory usage yet (they come from `reporting.realtime`
  events); the host shows uptime, load and disk temperatures.
- Unraid: field names follow the published GraphQL schema; check them on a
  real 7.2 server before the release.
- Media page: Jellyfin, Plex and *arr response shapes come from their API
  docs and fake-server tests, not yet from real servers. No media widgets yet
  (now playing, download speed): they come with "widget from integration".
- Plex libraries are counted by section and cached for 10 minutes; Jellyfin
  reports totals by type only, without library names.
- Prowlarr, Readarr and Bazarr are not supported by the *arr integration.
