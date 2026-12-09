<div align="center">

<img src="docs/logo.svg" width="88" height="88" alt="">

# Orbitale

**Your whole homelab in one live screen.**<br>
Proxmox, NAS, containers, services, media, smart home and more, read from the APIs you already have.<br>
One container. No Prometheus, no Grafana, no YAML to start.

[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-7c5cff?style=flat-square)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![React](https://img.shields.io/badge/React-TypeScript-3178C6?style=flat-square&logo=react&logoColor=white)](web/)
[![SQLite](https://img.shields.io/badge/storage-SQLite-003B57?style=flat-square&logo=sqlite&logoColor=white)](#how-it-works)
[![Docker](https://img.shields.io/badge/one-container-2496ED?style=flat-square&logo=docker&logoColor=white)](#quick-start)
[![Release](https://img.shields.io/badge/release-v0.5.0-7c5cff?style=flat-square)](https://github.com/XAER/orbitale/releases)
[![Build](https://github.com/XAER/orbitale/actions/workflows/build.yml/badge.svg?branch=master)](https://github.com/XAER/orbitale/actions/workflows/build.yml)
[![Status](https://img.shields.io/badge/status-pre--1.0-f59e0b?style=flat-square)](#releases)

**English** · [Italiano](README.it.md)

[Features](#features) · [Integrations](#integrations) · [Quick start](#quick-start) · [Screenshots](#screenshots) · [Configuration](#configuration) · [Releases](#releases) · [Roadmap](#roadmap) · [Built with AI](#built-with-ai) · [Contributing](#contributing)

<br>

<img src="docs/screenshots/hero.webp" alt="Orbitale overview in dark mode: alerts, clock, weather, Home Assistant and Forgejo values, Speedtest result and quick links" width="100%">

</div>

<br>

## Why Orbitale

Most homelab dashboards are either a page of links or a monitoring stack you
have to build first. Orbitale sits in between:

- **It reads, it doesn't ask you to export.** Point it at Proxmox, Synology,
  Portainer, Uptime Kuma, Traefik and friends with a read-only token. No
  exporters, no scrape configs, no agents to roll out.
- **Live by default.** Everything streams over Server-Sent Events. CPU, a
  stream starting on Jellyfin, a backend going down behind Traefik: the screen
  updates on its own.
- **History included.** A built-in SQLite time-series store keeps 10-second
  data for 48 hours, 1-minute data for 30 days and hourly data for a year.
- **Set up from the UI.** Integrations have a wizard with a connection test,
  certificate pinning and encrypted secrets. A YAML file exists for the few
  things that belong in a file.
- **Made to be looked at.** Light and dark themes, your accent color and font,
  a layout that works on a desktop, a wall-mounted tablet and a phone.

## Features

<table>
<tr>
<td width="50%" valign="top">

### 🖥️ Hosts and guests
Proxmox nodes, NAS boxes and agent hosts as cards with CPU, memory, disk,
network, temperatures and uptime. VMs and LXC containers in a table per node,
each with its own page and charts.

</td>
<td width="50%" valign="top">

### 📦 Containers
Every Docker environment from Portainer, or a Docker host directly, grouped
by stack with state, health, CPU and memory. Search and filter by state.

</td>
</tr>
<tr>
<td valign="top">

### ✅ Services and reverse proxies
Uptime Kuma monitors with response time, uptime and certificate expiry. Every
site behind Traefik, Caddy or Nginx Proxy Manager, on the Network page, with
its backends, their health and the certificate it really serves; Services
lists only the sites with a problem.

</td>
<td valign="top">

### 🎬 Media
Who is watching what on Jellyfin, Emby or Plex, with transcoding. Sonarr,
Radarr and Lidarr queues, upcoming releases and health. qBittorrent and
Transmission speeds and torrents. Immich photos and videos, space per user
and the background jobs still to run.

</td>
</tr>
<tr>
<td valign="top">

### 🏠 Widgets
Weather, a clock with greeting, notes, web search, live metrics, embedded
pages, and **Values**: any Home Assistant entity (or attribute) or any field
of a JSON API, with a picker, custom labels and time formats.

</td>
<td valign="top">

### 🔗 Quick links
Drag and drop tiles in three sizes, with icons fetched automatically from
[Dashboard Icons](https://github.com/homarr-labs/dashboard-icons). Open in the
same tab or a new one.

</td>
</tr>
<tr>
<td valign="top">

### 🛡️ Network and DNS
Traffic by host, and AdGuard Home or Pi-hole: queries, blocked share,
hourly chart, top domains and clients.

</td>
<td valign="top">

### 🎨 Yours
Accent color, font, corner radius and density from **Settings**, applied
live. English and Italian, following the browser; a new language is one file.

</td>
</tr>
</table>

## Integrations

Set up from **Integrations** in the UI. Credentials are stored encrypted, and
every integration **only reads**.

| | Service | What you get | Credentials |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/proxmox.png" width="28" alt=""> | **Proxmox VE** | Nodes as hosts, VMs and LXC containers | API token with `PVEAuditor` on `/` |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/synology.png" width="28" alt=""> | **Synology DSM** | The NAS as a host, volume and disk health, an overview banner when one is not healthy | A dedicated DSM user in the administrators group, without 2-step verification |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/truenas.png" width="28" alt=""> | **TrueNAS** (25.04+) | The system as a host, pool health and usage, alerts | Read-only Administrator API key, over HTTPS |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/unraid.png" width="28" alt=""> | **Unraid** (7.2+) | The server as a host, array and pools, parity checks, containers | API key with the Viewer role |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/portainer.png" width="28" alt=""> | **Portainer** | **Containers** page for every environment, by stack | Access token |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/docker.png" width="28" alt=""> | **Docker** | The same page for one Docker host, without Portainer | A mounted socket, a socket proxy (`CONTAINERS=1`, `INFO=1`) or a TCP address |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/uptime-kuma.png" width="28" alt=""> | **Uptime Kuma** | **Services** page: status, response times, certificates | API key (reads `/metrics`) |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/traefik.png" width="28" alt=""> | **Traefik** (v2, v3) | **Network** page: routers, backends with health, certificates | None, or the dashboard's basic auth |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/caddy.png" width="28" alt=""> | **Caddy** | **Network** page: every site of the config, upstreams, certificates | None: the admin API, see [below](#caddy-admin-api) |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/nginx-proxy-manager.png" width="28" alt=""> | **Nginx Proxy Manager** | **Network** page: proxy and redirection hosts, Let's Encrypt expiry | A user's email and password, without 2FA |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/adguard-home.png" width="28" alt=""> | **AdGuard Home** | DNS panel on **Network**, blocked share on the overview | Web UI username and password |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/pi-hole.png" width="28" alt=""> | **Pi-hole** v6 | The same DNS panel | App password, the web password, or none |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/jellyfin.png" width="28" alt=""> | **Jellyfin / Emby** | **Media**: streams with transcoding, library counts | API key |
| <img src="https://cdn.jsdelivr.net/gh/selfhst/icons/png/plex.png" width="28" alt=""> | **Plex** | **Media**: streams, size of every library | The owner's `X-Plex-Token` |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/sonarr.png" width="28" alt=""> | **Sonarr, Radarr, Lidarr** | **Media**: queue with problems, next 7 days, missing, health | API key (one integration per app) |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/qbittorrent.png" width="28" alt=""> | **qBittorrent** | **Media**: speeds and active torrents | Web UI login, or none if whitelisted |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/transmission.png" width="28" alt=""> | **Transmission** | **Media**: speeds and active torrents | RPC login, if set |
| <img src="https://cdn.jsdelivr.net/gh/selfhst/icons/png/home-assistant.png" width="28" alt=""> | **Home Assistant** | Entities and attributes for **Values** widgets; patterns like `sensor.*_temperature` | Long-lived access token |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/forgejo.png" width="28" alt=""> | **Forgejo / Gitea** | Open PRs and issues, unread notifications, whether the last Actions run of chosen repositories passed | Access token with read scopes |
| <img src="https://cdn.jsdelivr.net/gh/selfhst/icons/png/immich.png" width="28" alt=""> | **Immich** | **Media** page: photos, videos, library and disk, space per user and quota, background jobs, updates | An admin's API key |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/speedtest-tracker.png" width="28" alt=""> | **Speedtest Tracker** | Last download, upload, ping and result | API token (`results:read`), or none on older versions |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/tailscale.png" width="28" alt=""> | **Tailscale** | **Network** page: devices online and last seen, keys expiring within 14 days, client updates | API access token or OAuth client (`devices:core:read`) |
| `{ }` | **JSON API** | Any field of any HTTP API that answers JSON (`Label = data.items.0.value unit`) | Optional header, e.g. `X-Api-Key` |

Missing yours? The [roadmap](docs/integrations-roadmap.md) lists what comes
next, and an integration is one Go package with a fake-server test: see
[Contributing](#contributing).

## Quick start

Orbitale ships as one image with the server, the UI and the optional agent.
There is no public registry image yet, so build it once:

```sh
git clone https://github.com/XAER/orbitale.git orbitale && cd orbitale
docker build -t orbitale .
docker run -d --name orbitale --restart unless-stopped \
  -p 8080:8080 -v orbitale-data:/data orbitale
```

Then:

1. Open `http://<server>:8080`.
2. Set the admin password with the **setup code** printed in the container
   log (`docker logs orbitale`).
3. Go to **Integrations → Add integration**, pick a service, test the
   connection and save. Data shows up within seconds.

<details>
<summary><b>Docker Compose / Portainer stack</b></summary>

<br>

[`deploy/docker-compose.yml`](deploy/docker-compose.yml) is ready for a
Portainer stack, with the optional agent commented out:

```yaml
services:
  orbitale:
    image: orbitale:latest # or your registry
    container_name: orbitale
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - orbitale-data:/data

volumes:
  orbitale-data:
```

</details>

<details>
<summary><b>Optional agent</b></summary>

<br>

Use the agent for machines no integration covers, for example a bare-metal
box whose temperatures you want. It is a 10 MB Go binary that pushes CPU,
memory, disk, network and temperatures every 10 seconds and buffers up to an
hour when the server is away.

Create a token with `openssl rand -hex 24`, start the server with
`-e ORBITALE_AGENT_TOKEN=<token>`, then on each host:

```sh
docker run -d --name orbitale-agent --restart unless-stopped \
  --pid host --network host --user 0:0 \
  -v /:/host/root:ro -v /proc:/host/proc:ro -v /sys:/host/sys:ro \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ROOT=/host/root \
  -e ORBITALE_SERVER=http://<server>:8080 -e ORBITALE_TOKEN=<token> \
  --entrypoint /orbitale-agent orbitale
```

On bare metal, copy the `orbitale-agent` binary and use
[`deploy/orbitale-agent.service`](deploy/orbitale-agent.service). A host
whose agent stops shows as offline, and an admin can remove it with its
history.

The agent also records the busiest processes every round (programs using
at least 0.5% of the CPU, grouped by name and by container), so the host page
can tell you what kept the CPU busy at 3 AM. `ORBITALE_TOP_PROCESSES` sets
how many it keeps (default 8, `0` turns it off).

**On a NAS that an integration already reports** (Synology, TrueNAS,
Unraid), set `-e ORBITALE_HOSTNAME=<the host name shown in Orbitale>`: the
agent's more detailed data then replaces the integration's on the same card,
and storage health keeps coming from the integration. On Synology, run the
command above over SSH with `sudo`, or create the same container as a
project in Container Manager.

</details>

## Screenshots

<table>
<tr>
<td width="50%"><img src="docs/screenshots/overview-light.webp" alt="Overview in light mode: a strip of lab readings and CPU and memory charts by host"><br><sub><b>Overview</b> · readings, charts by host, live host cards</sub></td>
<td width="50%"><img src="docs/screenshots/proxies.webp" alt="Network page in dark mode with Caddy and Traefik routes, backends and certificate days"><br><sub><b>Reverse proxies</b> · routes, backend health, certificates</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/services.webp" alt="Services page with Uptime Kuma monitors"><br><sub><b>Services</b> · monitors, response times, uptime</sub></td>
<td><img src="docs/screenshots/media.webp" alt="Media page in dark mode with now playing, Jellyfin libraries and the Immich panel"><br><sub><b>Media</b> · now playing, libraries, Immich</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/containers.webp" alt="Containers page grouped by stack"><br><sub><b>Containers</b> · by environment and stack</sub></td>
<td><img src="docs/screenshots/network.webp" alt="Network page with its section index, traffic by host and the Speedtest panel"><br><sub><b>Network</b> · traffic, internet speed, DNS</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/host.webp" alt="Host detail page in dark mode with CPU, memory, network and temperature charts"><br><sub><b>Host detail</b> · every metric over time</sub></td>
<td><img src="docs/screenshots/integrations.webp" alt="Integrations catalog with a card per service"><br><sub><b>Integrations</b> · a wizard for every service</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/vpn.webp" alt="Tailscale panel on the Network page: devices online, addresses, keys expiring and client updates"><br><sub><b>Tailscale</b> · devices, keys, updates</sub></td>
<td align="center"><img src="docs/screenshots/phone.webp" alt="Overview on a phone in dark mode" width="45%"><br><sub><b>Phone</b> · one column, tab bar at the bottom</sub></td>
</tr>
</table>

<sub>Screenshots are taken from the current release, connected to demo servers with made-up data.</sub>

## How it works

```mermaid
flowchart LR
  subgraph lab[Your homelab]
    PVE[Proxmox · NAS · Docker]
    SVC[Uptime Kuma · Traefik · Caddy · NPM]
    MED[Jellyfin · Plex · *arr · torrents]
    HA[Home Assistant · JSON APIs]
    AG[Agent, optional]
  end
  subgraph orb[Orbitale container]
    INT[Integrations<br/>poll read-only APIs]
    API[Go server]
    DB[(SQLite<br/>10 s → 1 min → 1 h)]
    UI[React UI]
  end
  PVE & SVC & MED & HA --> INT
  AG -- push --> API
  INT --> API
  API <--> DB
  API -- SSE live --> UI
  UI --> B[Browser · tablet · phone]
```

| Part | What it is |
| --- | --- |
| **Server** (`cmd/orbitale`) | Go, one static binary, one port, one `/data` volume |
| **Storage** | SQLite (pure Go): raw 10 s for 48 h, 1 min for 30 days, 1 h for a year |
| **UI** (`web/`) | React, TypeScript and Vite, charts with uPlot, embedded in the binary |
| **Agent** (`cmd/orbitale-agent`) | Optional Go binary for hosts no integration sees |

## Configuration

Everything works from environment variables. A YAML file adds per-agent
tokens and retention: see [`orbitale.example.yaml`](orbitale.example.yaml).

| Variable | Default | Purpose |
| --- | --- | --- |
| `ORBITALE_LISTEN` | `:8080` | HTTP address |
| `ORBITALE_DATA_DIR` | `/data` | Database and secret key |
| `ORBITALE_CONFIG` | `/data/orbitale.yaml` | Optional config file |
| `ORBITALE_SECRET_KEY` | generated in `/data/secret.key` | 32-byte key (base64 or hex) that encrypts integration secrets |
| `ORBITALE_AGENT_TOKEN` | – | Shared token for the optional agent (16+ characters); unset turns the agent endpoint off |
| `ORBITALE_WEATHER_FORECAST_URL` | Open-Meteo | Forecast API for the weather widget, e.g. a self-hosted Open-Meteo |
| `ORBITALE_WEATHER_GEOCODING_URL` | Open-Meteo | Place search for the weather widget |
| `ORBITALE_DEBUG` | – | Any value turns on debug logs |

### Certificates

Self-signed services work: the wizard shows the certificate's fingerprint and
pins it. For services behind a private CA (Caddy's `tls internal`, step-ca, a
homelab root), add the CA once under **Settings → Trusted certificate
authorities** and every integration, and the reverse proxy certificate checks,
trust it.

### Caddy admin API

Caddy's admin API has no login and can replace the whole config, so don't
open it to the network. Leave it on `localhost:2019` (the default) and let
Caddy itself publish a read-only copy for Orbitale: only `GET`, only the two
paths Orbitale reads, only from Orbitale's address. With Orbitale on
`192.168.1.67`, add this site to the Caddyfile and reload:

```caddyfile
# Read-only window on the admin API, for Orbitale only.
:2020 {
	@orbitale {
		remote_ip 192.168.1.67
		method GET
		path /config/* /reverse_proxy/upstreams
	}
	handle @orbitale {
		reverse_proxy localhost:2019 {
			header_up Host localhost:2019
		}
	}
	respond 403
}
```

Then add the Caddy integration with the URL `http://<caddy>:2020`. The
certificate check connects to `<caddy>:443` by default; change **TLS address**
if Caddy serves HTTPS elsewhere. If Caddy runs in Docker, publish port 2020 as
well. A `403` means the request came from another address: Caddy's access log
shows which one.

<details>
<summary>Alternative: the admin API on the LAN</summary>

<br>

```caddyfile
{
	admin 192.168.1.13:2019
}
```

This exposes the read-write API, so allow port 2019 only from Orbitale's
address in the host firewall.

</details>

### Security notes

- Integrations only read, and secrets are encrypted with AES-GCM at rest.
- Dashboards are readable without login, like most homelab start pages;
  changing anything needs the admin password. Keep Orbitale on your LAN or
  behind your reverse proxy's authentication.

## Releases

| | |
| --- | --- |
| Latest release | **[0.5.0](https://github.com/XAER/orbitale/releases/tag/v0.5.0)** · 9 December 2026 · New look: denser instrument-panel layout, phone tab bar, real app logos, new font and accent |
| What changed | [CHANGELOG.md](CHANGELOG.md) · [all releases](https://github.com/XAER/orbitale/releases) |
| Known issues | [open issues](https://github.com/XAER/orbitale/issues) |

Orbitale is before 1.0. A minor version (0.**x**.0) adds features and may
change settings or the HTTP API; the changelog says when it does. A patch
version (0.4.**x**) only fixes bugs.

Every release is a `vX.Y.Z` tag, and CI publishes the image under three tags:

| Image tag | Follows | Use it for |
| --- | --- | --- |
| `:0.4` | the latest fix of 0.4 | a stack you want to update safely |
| `:0.5.0` | exactly that release | pinning, or going back |
| `:latest` | `master`, also between releases | trying what's next |

## Roadmap

Done: everything in the [integrations table](#integrations), widgets, quick
links, themes, English and Italian.

Next, from [docs/integrations-roadmap.md](docs/integrations-roadmap.md):

- [ ] Nextcloud, Paperless-ngx, Frigate
- [ ] UniFi, OPNsense, pfSense
- [ ] Prometheus queries, SNMP, NUT for UPS
- [ ] Media widgets and history charts for any value
- [ ] Alert rules with ntfy, Gotify or webhooks
- [ ] A public container image

## Built with AI

Orbitale is built with substantial help from AI coding assistants (Claude,
by Anthropic). AI writes much of the code, tests and documentation. A human
maintainer decides what goes in, reviews and tests every change on a real
homelab, and is responsible for it. Contributions made with AI are welcome
on the same terms: see [CONTRIBUTING.md](CONTRIBUTING.md#ai-assisted-contributions).

## Contributing

Issues and pull requests are welcome; for anything larger than a fix, open an
issue first. [CONTRIBUTING.md](CONTRIBUTING.md) covers translations, the
checks to run and how versions are released; [CHANGELOG.md](CHANGELOG.md)
lists what changed in each version. Development needs Go 1.26+ and Node 22+:

```sh
cd web && npm install && npm run build && cd ..   # UI into web/dist
go test ./...
ORBITALE_DATA_DIR=./.data ORBITALE_AGENT_TOKEN=dev-token-0123456789 go run ./cmd/orbitale
cd web && npm run dev                              # hot reload on :5173, API proxied to :8080
```

<details>
<summary><b>HTTP API</b></summary>

<br>

| Endpoint | Description |
| --- | --- |
| `GET /api/v1/stream` | Server-Sent Events: a `snapshot`, then updates (`host`, `guests`, `monitors`, `containers`, `media`, `values`, `proxies`, `tailnets`, `photos`, ...) |
| `GET /api/v1/hosts` | Current state of every host |
| `GET /api/v1/series?metric=cpu_usage_percent&range=24h` | History; `host=` and `label.<k>=` filter, resolution from the range |
| `GET /api/v1/monitors`, `/containers`, `/media`, `/values`, `/proxies`, `/tailnets`, `/photos` | What the integrations report |
| `POST /api/v1/ingest` | Agent push, `Authorization: Bearer <token>`, JSON array of batches, gzip optional |

</details>

## License

[AGPL-3.0](LICENSE). Running Orbitale in your own homelab carries no
obligations. If you distribute a modified version or offer it as a service,
you must publish your changes under the same license.

<div align="center">
<br>
<img src="docs/logo.svg" width="28" height="28" alt=""><br>
<sub>Made for homelabs.</sub>
</div>
