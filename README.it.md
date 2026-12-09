<div align="center">

<img src="docs/logo.svg" width="88" height="88" alt="">

# Orbitale

**Tutto il tuo homelab in una schermata, in tempo reale.**<br>
Proxmox, NAS, container, servizi, media e casa smart, letti dalle API che hai già.<br>
Un solo container. Niente Prometheus, niente Grafana, niente YAML per partire.

[![Licenza: AGPL-3.0](https://img.shields.io/badge/licenza-AGPL--3.0-7c5cff?style=flat-square)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![React](https://img.shields.io/badge/React-TypeScript-3178C6?style=flat-square&logo=react&logoColor=white)](web/)
[![SQLite](https://img.shields.io/badge/storage-SQLite-003B57?style=flat-square&logo=sqlite&logoColor=white)](#come-funziona)
[![Docker](https://img.shields.io/badge/un-container-2496ED?style=flat-square&logo=docker&logoColor=white)](#avvio-rapido)
[![Release](https://img.shields.io/badge/release-v0.5.0-7c5cff?style=flat-square)](https://github.com/XAER/orbitale/releases)
[![Build](https://github.com/XAER/orbitale/actions/workflows/build.yml/badge.svg?branch=master)](https://github.com/XAER/orbitale/actions/workflows/build.yml)
[![Stato](https://img.shields.io/badge/stato-pre--1.0-f59e0b?style=flat-square)](#release)

[English](README.md) · **Italiano**

[Funzioni](#funzioni) · [Integrazioni](#integrazioni) · [Avvio rapido](#avvio-rapido) · [Screenshot](#screenshot) · [Configurazione](#configurazione) · [Release](#release) · [Roadmap](#roadmap) · [Sviluppato con l'AI](#sviluppato-con-lai) · [Contribuire](#contribuire)

<br>

<img src="docs/screenshots/it/hero.webp" alt="Panoramica di Orbitale in tema scuro: avvisi, orologio, meteo, valori di Home Assistant e Forgejo, risultato di Speedtest e link rapidi" width="100%">

</div>

<br>

## Perché Orbitale

Le dashboard per homelab di solito sono o una pagina di link, o uno stack di
monitoraggio da costruire prima di vedere qualcosa. Orbitale sta nel mezzo:

- **Legge, non ti chiede di esportare.** Gli dai un token in sola lettura di
  Proxmox, Synology, Portainer, Uptime Kuma, Traefik e compagnia. Niente
  exporter, niente configurazioni di scrape, niente agent da distribuire.
- **In tempo reale, sempre.** Tutto arriva via Server-Sent Events. La CPU, uno
  stream che parte su Jellyfin, un backend che cade dietro Traefik: lo schermo
  si aggiorna da solo.
- **Lo storico è incluso.** Un archivio time-series su SQLite tiene i dati a
  10 secondi per 48 ore, al minuto per 30 giorni e all'ora per un anno.
- **Si configura dall'interfaccia.** Ogni integrazione ha un wizard con prova
  di connessione, pinning del certificato e segreti cifrati. Il file YAML
  resta per le poche cose che stanno meglio in un file.
- **Fatto per essere guardato.** Tema chiaro e scuro, il tuo colore e il tuo
  font, un layout che funziona su desktop, su un tablet a muro e sul telefono.

## Funzioni

<table>
<tr>
<td width="50%" valign="top">

### 🖥️ Host e guest
Nodi Proxmox, NAS e host con agent come schede con CPU, memoria, disco, rete,
temperature e uptime. VM e container LXC in una tabella per nodo, ognuno con
la sua pagina e i suoi grafici.

</td>
<td width="50%" valign="top">

### 📦 Container
Ogni ambiente Docker da Portainer, o un host Docker diretto, raggruppati per
stack con stato, salute, CPU e memoria. Ricerca e filtro per stato.

</td>
</tr>
<tr>
<td valign="top">

### ✅ Servizi e reverse proxy
I monitor di Uptime Kuma con tempo di risposta, uptime e scadenza dei
certificati. Ogni sito dietro Traefik, Caddy o Nginx Proxy Manager, nella
pagina Rete, con i suoi backend, il loro stato e il certificato che serve
davvero; in Servizi restano solo i siti con un problema.

</td>
<td valign="top">

### 🎬 Media
Chi sta guardando cosa su Jellyfin, Emby o Plex, con la transcodifica. Coda,
uscite in arrivo e salute di Sonarr, Radarr e Lidarr. Velocità e torrent di
qBittorrent e Transmission. Foto e video di Immich, spazio per utente e i
lavori in background ancora da fare.

</td>
</tr>
<tr>
<td valign="top">

### 🏠 Widget
Meteo, orologio con saluto, note, ricerca web, metriche live, pagine
incorporate e **Valori**: qualsiasi entità (o attributo) di Home Assistant o
campo di un'API JSON, con selettore, etichette e formati per le date.

</td>
<td valign="top">

### 🔗 Link rapidi
Riquadri trascinabili in tre dimensioni, con icone prese da sole da
[Dashboard Icons](https://github.com/homarr-labs/dashboard-icons). Si aprono
nella stessa scheda o in una nuova.

</td>
</tr>
<tr>
<td valign="top">

### 🛡️ Rete e DNS
Traffico per host, e AdGuard Home o Pi-hole: richieste, quota bloccata,
grafico orario, domini e client più frequenti.

</td>
<td valign="top">

### 🎨 Su misura
Colore d'accento, font, arrotondamento e densità da **Impostazioni**, applicati
subito. Italiano e inglese, secondo il browser; una nuova lingua è un file.

</td>
</tr>
</table>

## Integrazioni

Si configurano da **Integrazioni** nell'interfaccia. Le credenziali sono
salvate cifrate e ogni integrazione **legge soltanto**.

| | Servizio | Cosa ottieni | Credenziali |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/proxmox.png" width="28" alt=""> | **Proxmox VE** | Nodi come host, VM e container LXC | Token API con `PVEAuditor` su `/` |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/synology.png" width="28" alt=""> | **Synology DSM** | Il NAS come host, salute di volumi e dischi, banner in panoramica se qualcosa non va | Un utente DSM dedicato nel gruppo administrators, senza verifica in due passaggi |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/truenas.png" width="28" alt=""> | **TrueNAS** (25.04+) | Il sistema come host, salute e uso dei pool, avvisi | Chiave API di un Read-only Administrator, via HTTPS |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/unraid.png" width="28" alt=""> | **Unraid** (7.2+) | Il server come host, array e pool, controlli di parità, container | Chiave API con ruolo Viewer |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/portainer.png" width="28" alt=""> | **Portainer** | Pagina **Container** con ogni ambiente, per stack | Access token |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/docker.png" width="28" alt=""> | **Docker** | La stessa pagina per un host Docker, senza Portainer | Socket montato, socket proxy (`CONTAINERS=1`, `INFO=1`) o indirizzo TCP |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/uptime-kuma.png" width="28" alt=""> | **Uptime Kuma** | Pagina **Servizi**: stato, tempi di risposta, certificati | Chiave API (legge `/metrics`) |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/traefik.png" width="28" alt=""> | **Traefik** (v2, v3) | Pagina **Rete**: router, backend con stato, certificati | Nessuna, o la basic auth della dashboard |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/caddy.png" width="28" alt=""> | **Caddy** | Pagina **Rete**: ogni sito della configurazione, upstream, certificati | Nessuna: l'API di amministrazione, vedi [sotto](#api-di-amministrazione-di-caddy) |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/nginx-proxy-manager.png" width="28" alt=""> | **Nginx Proxy Manager** | Pagina **Rete**: proxy host e redirect, scadenza Let's Encrypt | Email e password di un utente, senza 2FA |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/adguard-home.png" width="28" alt=""> | **AdGuard Home** | Pannello DNS in **Rete**, quota bloccata in panoramica | Utente e password dell'interfaccia web |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/pi-hole.png" width="28" alt=""> | **Pi-hole** v6 | Lo stesso pannello DNS | App password, la password web, o nessuna |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/jellyfin.png" width="28" alt=""> | **Jellyfin / Emby** | **Media**: stream con transcodifica, conteggi delle librerie | Chiave API |
| <img src="https://cdn.jsdelivr.net/gh/selfhst/icons/png/plex.png" width="28" alt=""> | **Plex** | **Media**: stream, dimensione di ogni libreria | L'`X-Plex-Token` del proprietario |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/sonarr.png" width="28" alt=""> | **Sonarr, Radarr, Lidarr** | **Media**: coda con problemi, prossimi 7 giorni, mancanti, salute | Chiave API (un'integrazione per app) |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/qbittorrent.png" width="28" alt=""> | **qBittorrent** | **Media**: velocità e torrent attivi | Login della Web UI, o nessuno se in whitelist |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/transmission.png" width="28" alt=""> | **Transmission** | **Media**: velocità e torrent attivi | Login RPC, se impostato |
| <img src="https://cdn.jsdelivr.net/gh/selfhst/icons/png/home-assistant.png" width="28" alt=""> | **Home Assistant** | Entità e attributi per i widget **Valori**; pattern come `sensor.*_temperature` | Token di accesso a lunga vita |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/forgejo.png" width="28" alt=""> | **Forgejo / Gitea** | PR e issue aperte, notifiche non lette, esito dell'ultima esecuzione di Actions dei repository scelti | Token di accesso con permessi di lettura |
| <img src="https://cdn.jsdelivr.net/gh/selfhst/icons/png/immich.png" width="28" alt=""> | **Immich** | Pagina **Media**: foto, video, libreria e disco, spazio e quota per utente, lavori in background, aggiornamenti | Chiave API di un amministratore |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/speedtest-tracker.png" width="28" alt=""> | **Speedtest Tracker** | Ultimi download, upload, ping ed esito | Token API (`results:read`), o nessuno nelle versioni vecchie |
| <img src="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/tailscale.png" width="28" alt=""> | **Tailscale** | Pagina **Rete**: dispositivi online e ultimo contatto, chiavi in scadenza entro 14 giorni, aggiornamenti del client | Token di accesso API o client OAuth (`devices:core:read`) |
| `{ }` | **API JSON** | Qualsiasi campo di qualsiasi API HTTP che risponde in JSON (`Etichetta = data.items.0.value unità`) | Header facoltativo, ad esempio `X-Api-Key` |

Manca il tuo? La [roadmap](docs/integrations-roadmap.md) elenca i prossimi,
e un'integrazione è un pacchetto Go con un test su server finto: vedi
[Contribuire](#contribuire).

## Avvio rapido

Orbitale è un'unica immagine con server, interfaccia e agent facoltativo.
Non c'è ancora un'immagine su un registry pubblico, quindi costruiscila una
volta:

```sh
git clone https://github.com/XAER/orbitale.git orbitale && cd orbitale
docker build -t orbitale .
docker run -d --name orbitale --restart unless-stopped \
  -p 8080:8080 -v orbitale-data:/data orbitale
```

Poi:

1. Apri `http://<server>:8080`.
2. Imposta la password di amministratore con il **codice di configurazione**
   che trovi nel log del container (`docker logs orbitale`).
3. Vai in **Integrazioni → Aggiungi integrazione**, scegli un servizio, prova
   la connessione e salva. I dati compaiono in pochi secondi.

<details>
<summary><b>Docker Compose / stack di Portainer</b></summary>

<br>

[`deploy/docker-compose.yml`](deploy/docker-compose.yml) è pronto per uno
stack di Portainer, con l'agent commentato:

```yaml
services:
  orbitale:
    image: orbitale:latest # o il tuo registry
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
<summary><b>Agent facoltativo</b></summary>

<br>

Usa l'agent per le macchine che nessuna integrazione vede, ad esempio un
server bare metal di cui vuoi le temperature. È un binario Go di circa 10 MB
che invia CPU, memoria, disco, rete e temperature ogni 10 secondi e tiene in
memoria fino a un'ora di dati se il server non risponde.

Crea un token con `openssl rand -hex 24`, avvia il server con
`-e ORBITALE_AGENT_TOKEN=<token>`, poi su ogni host:

```sh
docker run -d --name orbitale-agent --restart unless-stopped \
  --pid host --network host --user 0:0 \
  -v /:/host/root:ro -v /proc:/host/proc:ro -v /sys:/host/sys:ro \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ROOT=/host/root \
  -e ORBITALE_SERVER=http://<server>:8080 -e ORBITALE_TOKEN=<token> \
  --entrypoint /orbitale-agent orbitale
```

Su bare metal copia il binario `orbitale-agent` e usa
[`deploy/orbitale-agent.service`](deploy/orbitale-agent.service). Un host il
cui agent si ferma risulta offline, e un amministratore può rimuoverlo con il
suo storico.

L'agent registra anche i processi più pesanti a ogni giro (i programmi che
usano almeno lo 0,5% della CPU, raggruppati per nome e per container), così
la pagina dell'host ti dice cosa teneva occupata la CPU alle 3 di notte.
`ORBITALE_TOP_PROCESSES` decide quanti ne tiene (predefinito 8, `0` lo spegne).

**Su un NAS che un'integrazione già riporta** (Synology, TrueNAS, Unraid),
imposta `-e ORBITALE_HOSTNAME=<il nome dell'host in Orbitale>`: i dati più
dettagliati dell'agent sostituiscono quelli dell'integrazione sulla stessa
scheda, e la salute dei dischi continua ad arrivare dall'integrazione. Su
Synology lancia il comando qui sopra via SSH con `sudo`, oppure crea lo stesso
container come progetto in Container Manager.

</details>

## Screenshot

<table>
<tr>
<td width="50%"><img src="docs/screenshots/it/overview-light.webp" alt="Panoramica in tema chiaro: striscia di letture del lab e grafici di CPU e memoria per host"><br><sub><b>Panoramica</b> · letture, grafici per host, schede live</sub></td>
<td width="50%"><img src="docs/screenshots/it/proxies.webp" alt="Pagina Rete in tema scuro con le rotte di Caddy e Traefik, backend e giorni dei certificati"><br><sub><b>Reverse proxy</b> · rotte, stato dei backend, certificati</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/it/services.webp" alt="Pagina Servizi con i monitor di Uptime Kuma"><br><sub><b>Servizi</b> · monitor, tempi di risposta, uptime</sub></td>
<td><img src="docs/screenshots/it/media.webp" alt="Pagina Media in tema scuro con riproduzioni in corso, librerie di Jellyfin e il pannello di Immich"><br><sub><b>Media</b> · in riproduzione, librerie, Immich</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/it/containers.webp" alt="Pagina Container raggruppata per stack"><br><sub><b>Container</b> · per ambiente e stack</sub></td>
<td><img src="docs/screenshots/it/network.webp" alt="Pagina Rete con l'indice delle sezioni, il traffico per host e il pannello di Speedtest"><br><sub><b>Rete</b> · traffico, velocità internet, DNS</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/it/host.webp" alt="Dettaglio host in tema scuro con grafici di CPU, memoria, rete e temperatura"><br><sub><b>Dettaglio host</b> · ogni metrica nel tempo</sub></td>
<td><img src="docs/screenshots/it/integrations.webp" alt="Catalogo delle integrazioni con una scheda per servizio"><br><sub><b>Integrazioni</b> · un wizard per ogni servizio</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/it/vpn.webp" alt="Pannello Tailscale nella pagina Rete: dispositivi online, indirizzi, chiavi in scadenza e aggiornamenti del client"><br><sub><b>Tailscale</b> · dispositivi, chiavi, aggiornamenti</sub></td>
<td align="center"><img src="docs/screenshots/it/phone.webp" alt="Panoramica su telefono in tema scuro" width="45%"><br><sub><b>Telefono</b> · una colonna, tab bar in basso</sub></td>
</tr>
</table>

<sub>Gli screenshot sono presi dalla versione attuale, collegata a server dimostrativi con dati inventati.</sub>

## Come funziona

```mermaid
flowchart LR
  subgraph lab[Il tuo homelab]
    PVE[Proxmox · NAS · Docker]
    SVC[Uptime Kuma · Traefik · Caddy · NPM]
    MED[Jellyfin · Plex · *arr · torrent]
    HA[Home Assistant · API JSON]
    AG[Agent, facoltativo]
  end
  subgraph orb[Container di Orbitale]
    INT[Integrazioni<br/>leggono API in sola lettura]
    API[Server Go]
    DB[(SQLite<br/>10 s → 1 min → 1 h)]
    UI[Interfaccia React]
  end
  PVE & SVC & MED & HA --> INT
  AG -- push --> API
  INT --> API
  API <--> DB
  API -- SSE live --> UI
  UI --> B[Browser · tablet · telefono]
```

| Parte | Cos'è |
| --- | --- |
| **Server** (`cmd/orbitale`) | Go, un unico binario statico, una porta, un volume `/data` |
| **Archivio** | SQLite (Go puro): dati a 10 s per 48 h, al minuto per 30 giorni, all'ora per un anno |
| **Interfaccia** (`web/`) | React, TypeScript e Vite, grafici con uPlot, inclusa nel binario |
| **Agent** (`cmd/orbitale-agent`) | Binario Go facoltativo per gli host che nessuna integrazione vede |

## Configurazione

Tutto funziona con variabili d'ambiente. Un file YAML aggiunge token per
singolo agent e conservazione dei dati: vedi
[`orbitale.example.yaml`](orbitale.example.yaml).

| Variabile | Predefinito | A cosa serve |
| --- | --- | --- |
| `ORBITALE_LISTEN` | `:8080` | Indirizzo HTTP |
| `ORBITALE_DATA_DIR` | `/data` | Database e chiave segreta |
| `ORBITALE_CONFIG` | `/data/orbitale.yaml` | File di configurazione facoltativo |
| `ORBITALE_SECRET_KEY` | generata in `/data/secret.key` | Chiave di 32 byte (base64 o hex) che cifra i segreti delle integrazioni |
| `ORBITALE_AGENT_TOKEN` | – | Token condiviso per l'agent facoltativo (16+ caratteri); se manca, l'endpoint dell'agent è spento |
| `ORBITALE_WEATHER_FORECAST_URL` | Open-Meteo | API delle previsioni per il widget meteo, ad esempio un Open-Meteo self-hosted |
| `ORBITALE_WEATHER_GEOCODING_URL` | Open-Meteo | Ricerca dei luoghi per il widget meteo |
| `ORBITALE_DEBUG` | – | Qualsiasi valore attiva i log di debug |

### Certificati

I servizi con certificato autofirmato funzionano: il wizard mostra l'impronta
del certificato e la fissa. Per i servizi dietro una CA privata (`tls
internal` di Caddy, step-ca, una root del tuo homelab), aggiungi la CA una
volta in **Impostazioni → Autorità di certificazione attendibili**: ogni
integrazione, e il controllo dei certificati dei reverse proxy, la useranno.

### API di amministrazione di Caddy

L'API di amministrazione di Caddy non ha login e può sostituire l'intera
configurazione, quindi non aprirla alla rete. Lasciala su `localhost:2019`
(il default) e fai pubblicare a Caddy stesso una copia in sola lettura per
Orbitale: solo `GET`, solo i due percorsi che Orbitale legge, solo
dall'indirizzo di Orbitale. Con Orbitale su `192.168.1.67`, aggiungi questo
sito al Caddyfile e ricarica:

```caddyfile
# Finestra in sola lettura sull'API di amministrazione, solo per Orbitale.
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

Poi aggiungi l'integrazione Caddy con l'URL `http://<caddy>:2020`. Il
controllo dei certificati si collega di default a `<caddy>:443`; cambia
**Indirizzo TLS** se Caddy serve HTTPS altrove. Se Caddy gira in Docker,
pubblica anche la porta 2020. Un `403` vuol dire che la richiesta arriva da un
altro indirizzo: il log di accesso di Caddy mostra quale.

<details>
<summary>Alternativa: l'API di amministrazione sulla LAN</summary>

<br>

```caddyfile
{
	admin 192.168.1.13:2019
}
```

Così l'API è esposta in lettura e scrittura: nel firewall dell'host apri la
porta 2019 solo all'indirizzo di Orbitale.

</details>

### Note sulla sicurezza

- Le integrazioni leggono soltanto, e i segreti sono cifrati con AES-GCM.
- Le dashboard si leggono senza login, come la maggior parte delle pagine
  iniziali per homelab; per cambiare qualcosa serve la password di
  amministratore. Tieni Orbitale nella tua LAN o dietro l'autenticazione del
  tuo reverse proxy.

## Release

| | |
| --- | --- |
| Ultima release | **[0.5.0](https://github.com/XAER/orbitale/releases/tag/v0.5.0)** · 9 dicembre 2026 · Nuovo aspetto: layout più denso da pannello strumenti, tab bar su phone, loghi veri delle app, nuovo font e accento |
| Cosa è cambiato | [CHANGELOG.md](CHANGELOG.md) (in inglese) · [tutte le release](https://github.com/XAER/orbitale/releases) |
| Problemi noti | [issue aperte](https://github.com/XAER/orbitale/issues) |

Orbitale è prima della 1.0. Una versione minor (0.**x**.0) aggiunge funzioni e
può cambiare impostazioni o API HTTP; il changelog lo segnala. Una versione
patch (0.4.**x**) corregge soltanto bug.

Ogni release è un tag `vX.Y.Z` e la CI pubblica l'immagine con tre tag:

| Tag dell'immagine | Segue | Usalo per |
| --- | --- | --- |
| `:0.4` | l'ultima correzione della 0.4 | uno stack da aggiornare in sicurezza |
| `:0.5.0` | esattamente quella release | fissare una versione o tornare indietro |
| `:latest` | `master`, anche tra una release e l'altra | provare le novità |

## Roadmap

Fatto: tutto quello che c'è nella [tabella delle integrazioni](#integrazioni),
widget, link rapidi, temi, italiano e inglese.

Prossimi passi, da [docs/integrations-roadmap.md](docs/integrations-roadmap.md):

- [ ] Nextcloud, Paperless-ngx, Frigate
- [ ] UniFi, OPNsense, pfSense
- [ ] Query Prometheus, SNMP, NUT per gli UPS
- [ ] Widget media e grafici storici per qualsiasi valore
- [ ] Regole di allerta con ntfy, Gotify o webhook
- [ ] Un'immagine container pubblica

## Sviluppato con l'AI

Orbitale è sviluppato con un aiuto sostanziale di assistenti di
programmazione basati su AI (Claude, di Anthropic). L'AI scrive buona parte
del codice, dei test e della documentazione. Un maintainer umano decide cosa
entra, rivede e prova ogni modifica su un homelab vero, e ne è responsabile.
I contributi fatti con l'AI sono benvenuti alle stesse condizioni: vedi
[CONTRIBUTING.md](CONTRIBUTING.md#ai-assisted-contributions).

## Contribuire

Issue e pull request sono benvenute; per qualcosa di più grande di una
correzione, apri prima una issue. [CONTRIBUTING.md](CONTRIBUTING.md) spiega
le traduzioni, i controlli da lanciare e come si pubblicano le versioni;
[CHANGELOG.md](CHANGELOG.md) elenca cosa cambia in ogni versione. Per lo
sviluppo servono Go 1.26+ e Node 22+:

```sh
cd web && npm install && npm run build && cd ..   # interfaccia in web/dist
go test ./...
ORBITALE_DATA_DIR=./.data ORBITALE_AGENT_TOKEN=dev-token-0123456789 go run ./cmd/orbitale
cd web && npm run dev                              # hot reload su :5173, API inoltrate a :8080
```

<details>
<summary><b>API HTTP</b></summary>

<br>

| Endpoint | Descrizione |
| --- | --- |
| `GET /api/v1/stream` | Server-Sent Events: uno `snapshot`, poi gli aggiornamenti (`host`, `guests`, `monitors`, `containers`, `media`, `values`, `proxies`, `tailnets`, `photos`, ...) |
| `GET /api/v1/hosts` | Stato attuale di ogni host |
| `GET /api/v1/series?metric=cpu_usage_percent&range=24h` | Storico; filtri `host=` e `label.<k>=`, risoluzione scelta dall'intervallo |
| `GET /api/v1/monitors`, `/containers`, `/media`, `/values`, `/proxies`, `/tailnets`, `/photos` | Quello che riportano le integrazioni |
| `POST /api/v1/ingest` | Invio dell'agent, `Authorization: Bearer <token>`, array JSON di batch, gzip facoltativo |

</details>

## Licenza

[AGPL-3.0](LICENSE). Usare Orbitale nel tuo homelab non comporta obblighi. Se
distribuisci una versione modificata o la offri come servizio, devi pubblicare
le modifiche con la stessa licenza.

<div align="center">
<br>
<img src="docs/logo.svg" width="28" height="28" alt=""><br>
<sub>Fatto per gli homelab.</sub>
</div>
