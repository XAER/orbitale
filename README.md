# Orbitale

A self-hosted homelab dashboard that collects its own metrics. One container
runs the server, the time-series storage and the UI; a small agent on each
host pushes CPU, memory, disk, network and temperature data every 10 seconds.
No Prometheus, Grafana or InfluxDB to set up first.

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
| Uptime Kuma | **Services** page: monitor status, response time history, certificates | API key (reads `/metrics`) |
| AdGuard Home | DNS panel on **Network**, blocked share on the overview | Web UI username and password |
| Synology DSM | The NAS as a host (CPU, memory, network, temperatures) and volume and disk health, with an overview banner when one is not healthy | A dedicated DSM user in the administrators group, without 2-step verification |

## How it works

```
agent (each host) ──push──▶ orbitale server ──SSE──▶ browser
                              ├─ SQLite: raw 10 s (48 h) → 1 min (30 d) → 1 h (1 y)
                              └─ embedded React UI
```

- **Server** (`cmd/orbitale`): Go, single static binary, one port, one `/data` volume.
- **Agent** (`cmd/orbitale-agent`): Go, about 10 MB, keeps up to one hour of
  data in memory if the server is unreachable.
- **UI** (`web/`): React + TypeScript + Vite, charts with uPlot, served by the server.

## Quick start

```sh
TOKEN=$(openssl rand -hex 24)
docker run -d --name orbitale -p 8080:8080 -v orbitale-data:/data \
  -e ORBITALE_AGENT_TOKEN=$TOKEN <image>
```

Then run the agent on every host. In Docker:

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
A Portainer stack is in [`deploy/docker-compose.yml`](deploy/docker-compose.yml).

## Configuration

Everything works from environment variables; a YAML file adds per-agent
tokens and retention. See [`orbitale.example.yaml`](orbitale.example.yaml).

| Variable | Default | Purpose |
| --- | --- | --- |
| `ORBITALE_LISTEN` | `:8080` | HTTP address |
| `ORBITALE_DATA_DIR` | `/data` | Database location |
| `ORBITALE_CONFIG` | `/data/orbitale.yaml` | Optional config file |
| `ORBITALE_AGENT_TOKEN` | – | Single shared agent token (16+ characters) |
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
