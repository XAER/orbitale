# Integrations roadmap

What Orbitale should read before a public release, grouped by how many
homelabs run it. Every integration only reads, uses the shared API helper
(`internal/integrations/api.go`) and ships with a fake-server test.

## Done

Proxmox VE, Portainer, Uptime Kuma, AdGuard Home, Synology DSM, Pi-hole v6,
Docker (socket, socket proxy or TCP), TrueNAS (25.04+, WebSocket API), Unraid
(7.2+, GraphQL API), and the Media page: Jellyfin (and Emby), Plex, Sonarr,
Radarr, Lidarr, qBittorrent, Transmission; Home Assistant and generic JSON
APIs, shown through the Values widget; reverse proxies (Traefik, Caddy, Nginx
Proxy Manager) on the Services page, with certificate checks; Forgejo and
Gitea, Immich, Speedtest Tracker and Tailscale as values for widgets.

## Before the first public release

Every integration planned for the first release is done. What is left is
framework work (see below) and a public container image.

## Soon after

| Integration | What it adds |
| --- | --- |
| Nextcloud, Paperless-ngx | Storage use, item counts, background jobs |
| UniFi Network, OPNsense, pfSense | WAN status, clients, throughput per interface |
| Frigate | Cameras online, recent events |
| Prometheus (query) | Any PromQL value as a widget, for users who already run it |
| SNMP | Switches and UPS (battery, load, runtime) |
| NUT (Network UPS Tools) | UPS state, shown as a banner on power loss |

## Framework work that helps every integration

- Integration icons in the catalog (dashboardicons.com, already used by links).
- "Widget from integration": the Values widget already shows readings that
  integrations report (Home Assistant, JSON). Next: media widgets (now
  playing, download speed) and history charts for numeric values.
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
- Media page: checked against a real Jellyfin setup; Plex and the apps not
  tried there rely on their API docs and fake-server tests. No media widgets yet
  (now playing, download speed): they come with "widget from integration".
- Plex libraries are counted by section and cached for 10 minutes; Jellyfin
  reports totals by type only, without library names.
- Prowlarr, Readarr and Bazarr are not supported by the *arr integration.
- Home Assistant: reads `/api/states` over REST on every poll (one request);
  no WebSocket subscription yet, so changes show at the next poll (15 s by
  default). Entities are listed by id or pattern in the integration, not
  picked from a list.
- JSON API: GET only, one header; no JSONPath filters, only dotted paths with
  array indexes and `#` for counts.
- Traefik: HTTP routers only (no TCP or UDP routers); backend health shows
  only when the service has a health check. Certificates are read with a TLS
  connection to each host (at most every hour), since the API does not list
  them.
- Caddy: needs the admin API reachable from Orbitale (it is read-write; see
  the README). No version in the API. Upstream health shows only failures
  counted by passive health checks.
- Nginx Proxy Manager: proxy and redirection hosts, not streams or 404 hosts;
  certificate expiry comes from NPM's database, without a TLS check. A user
  with two-factor authentication cannot be used.
- Forgejo / Gitea: open PRs and issues are counted up to 50 (shown as 50+);
  Actions runs need the /actions/tasks API (Forgejo 9+, Gitea 1.22+).
- Immich, Speedtest Tracker, Tailscale: response shapes from API docs and
  fake-server tests, not yet from real servers. Speedtest Tracker has no
  history chart yet (it comes with value history).
