# Orbitale

A self-hosted homelab dashboard. One container runs the server, the
time-series storage and the UI, and reads your services through integrations
set up from the UI (Proxmox, Synology, Portainer, Uptime Kuma, AdGuard Home...).
An optional agent covers hosts no integration can see. No Prometheus, Grafana
or InfluxDB to set up first.

> Status: early development (v0.1). Overview, hosts, containers, services and
> network pages work with live data; quick links and the lab's look are
> editable from the UI, and a widget zone above the links holds weather, clock,
> notes, search, live values and embedded pages.

The UI is available in English and Italian and follows the browser language;
adding a language is one file, see [CONTRIBUTING.md](CONTRIBUTING.md#translations).

## Integrations

Set up from **Integrations** in the UI (admin login); credentials are stored
encrypted and every integration only reads.

| Service | What it adds | Credentials |
| --- | --- | --- |
| Proxmox VE | Nodes as hosts, VMs and LXC containers | API token with `PVEAuditor` on `/` |
| Portainer | **Containers** page: every Docker environment, by stack, with CPU and memory | Access token |
| TrueNAS (25.04+) | The system as a host (uptime, load, disk temperatures), pool health and usage, active alerts as warnings | A user with the Read-only Administrator role and its API key, over HTTPS |
| Unraid (7.2+) | The server as a host (CPU, memory, temperatures), array and pool health and usage, parity checks, Docker containers | API key with the Viewer role |
| Docker | Same **Containers** page for one Docker host, without Portainer | None: a mounted socket (add its group with `group_add`), a socket proxy with `CONTAINERS=1` and `INFO=1`, or a TCP address |
| Uptime Kuma | **Services** page: monitor status, response time history, certificates | API key (reads `/metrics`) |
| AdGuard Home | DNS panel on **Network**, blocked share on the overview | Web UI username and password |
| Pi-hole v6 | Same DNS panel as AdGuard Home | App password (works with 2FA), the web password, or none |
| Synology DSM | The NAS as a host (CPU, memory, network, temperatures) and volume and disk health, with an overview banner when one is not healthy | A dedicated DSM user in the administrators group, without 2-step verification |
| Jellyfin / Emby | **Media** page: who is watching what, transcoding, library counts | API key |
| Plex | **Media** page: active streams with transcoding, size of every library | The owner's `X-Plex-Token` |
| Sonarr, Radarr, Lidarr | **Media** page: queue with import problems, next 7 days, missing items, health warnings | API key (one integration per app) |
| qBittorrent | **Media** page: speeds and active torrents | Web UI username and password, or none if Orbitale is whitelisted |
| Transmission | **Media** page: speeds and active torrents | RPC username and password, if set |
| Home Assistant | Chosen entities (temperatures, doors, lights, energy) for **Values** widgets; patterns like `sensor.*_temperature` work | Long-lived access token |
| JSON API | Any value of any HTTP API that answers JSON, picked by path (`Label = data.items.0.value unit`), for **Values** widgets | Optional header (e.g. `Authorization` or `X-Api-Key`) |

## How it works

```
integrations ◀──poll───┐
                       ├── orbitale server ──SSE──▶ browser
agent (optional) ─push─┘         ├─ SQLite: raw 10 s (48 h) → 1 min (30 d) → 1 h (1 y)
                                 └─ embedded React UI
```

- **Server** (`cmd/orbitale`): Go, single static binary, one port, one `/data` volume.
- **Agent** (`cmd/orbitale-agent`, optional): Go, about 10 MB, pushes CPU,
  memory, disk, network and temperature data every 10 seconds and keeps up to
  one hour in memory if the server is unreachable.
- **UI** (`web/`): React + TypeScript + Vite, charts with uPlot, served by the server.

## Quick start

```sh
docker run -d --name orbitale -p 8080:8080 -v orbitale-data:/data <image>
```

Open `http://<server>:8080`, set the admin password with the setup code from
the container log, then add integrations from **Integrations**.

### Optional agent

Use the agent for hosts that no integration covers, for example a bare-metal
machine whose temperatures you want. Create a token with
`TOKEN=$(openssl rand -hex 24)`, add `-e ORBITALE_AGENT_TOKEN=$TOKEN` to the
server, then run the agent on each host with the same token. In Docker:

```sh
docker run -d --name orbitale-agent --restart unless-stopped \
  --pid host --network host --user 0:0 \
  -v /:/host/root:ro -v /proc:/host/proc:ro -v /sys:/host/sys:ro \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ROOT=/host/root \
  -e ORBITALE_SERVER=http://<server>:8080 -e ORBITALE_TOKEN=$TOKEN \
  --entrypoint /orbitale-agent <image>
```

On bare metal (for example a Proxmox node), copy the `orbitale-agent` binary
and use [`deploy/orbitale-agent.service`](deploy/orbitale-agent.service).
A Portainer stack is in [`deploy/docker-compose.yml`](deploy/docker-compose.yml),
with the agent commented out. A host whose agent stops shows as offline; an
admin can remove it, with its history, from its page.

## Configuration

Everything works from environment variables; a YAML file adds per-agent
tokens and retention. See [`orbitale.example.yaml`](orbitale.example.yaml).

| Variable | Default | Purpose |
| --- | --- | --- |
| `ORBITALE_LISTEN` | `:8080` | HTTP address |
| `ORBITALE_DATA_DIR` | `/data` | Database location |
| `ORBITALE_CONFIG` | `/data/orbitale.yaml` | Optional config file |
| `ORBITALE_AGENT_TOKEN` | – | Single shared token for the optional agent (16+ characters); unset turns the agent endpoint off |
| `ORBITALE_WEATHER_FORECAST_URL` | Open-Meteo | Forecast API for the weather widget, e.g. a self-hosted Open-Meteo |
| `ORBITALE_WEATHER_GEOCODING_URL` | Open-Meteo | Place search for the weather widget |

## API

| Endpoint | Description |
| --- | --- |
| `POST /api/v1/ingest` | Agent push, `Authorization: Bearer <token>`, JSON array of batches, gzip optional |
| `GET /api/v1/hosts` | Current state of every host |
| `GET /api/v1/series?metric=cpu_usage_percent&range=24h` | History; `host=` and `label.<k>=` filter, resolution picked from the range |
| `GET /api/v1/stream` | Server-Sent Events: `snapshot`, then `host` updates |

## Development

Requires Go 1.26+ and Node 22+.

```sh
cd web && npm install && npm run build && cd ..   # UI into web/dist
go test ./...
ORBITALE_DATA_DIR=./.data ORBITALE_AGENT_TOKEN=dev-token-0123456789 go run ./cmd/orbitale
ORBITALE_SERVER=http://localhost:8080 ORBITALE_TOKEN=dev-token-0123456789 go run ./cmd/orbitale-agent
cd web && npm run dev   # UI with hot reload on :5173, API proxied to :8080
```

## License

[AGPL-3.0](LICENSE). Running Orbitale in your own homelab carries no
obligations; if you distribute a modified version or offer it as a service,
you must publish your changes under the same license.
