# Changelog

All notable changes to Orbitale are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). Until 1.0 the minor version
(0.**x**.0) marks new features and the patch version (0.1.**x**) marks fixes.

Every release is a `vX.Y.Z` git tag. The image is published as
`ghcr.io/xaer/orbitale:X.Y.Z`, plus `:X.Y` for the latest patch of a
minor version. `:latest` follows `master`.

## [Unreleased]

## [0.5.2] - 2026-12-30

### Fixed

- Agent on macOS: it reported `/dev` as a disk that is always 100% full,
  every system volume as a copy of the main disk, and mounted simulator
  images. It now reports the main disk and the writable volumes under
  `/Volumes`.

## [0.5.1] - 2026-12-09

### Fixed

- Phone: the page no longer shows through under the bottom tab bar in
  Safari; the bar reaches the bottom edge of the screen.
- Phone: quick links are one full-width list under hairlines, with icon,
  name and address, instead of boxes that left a third of the screen
  empty.

## [0.5.0] - 2026-12-09

A restyle towards an instrument panel: denser, hairlines instead of boxes,
smaller radii and a tab bar on the phone.

### Added

- Overview: one "Needs attention" block (hosts offline, services down,
  storage problems), most severe first (#41).
- Phone: bottom tab bar with labels for Overview, Hosts, Services and
  Media; More opens the other pages and the theme (#44, #9).
- Real logos for Radarr, Lidarr, Readarr, Prowlarr and Whisparr, served by
  Orbitale from `/api/v1/icons/{name}` (#42).
- Charts have their own legend: host colour, name and the value under the
  cursor; click a name to hide or show it (#36).
- Wide tables on phones fade on the side that still has columns (#6).

### Changed

- Usage bars stay neutral below 80% and turn warning and critical above
  80% and 92%; progress bars (downloads, imports) never change colour (#37).
- Numbers use the UI font with tabular figures; monospace is kept for IPs,
  URLs, images, paths and versions (#38).
- Data sections sit under a hairline instead of inside cards; radii are
  smaller (#39).
- Overview shows one strip of readings instead of KPI tiles; Services and
  Media show a one-line summary (#40).
- Tags and badges are coloured text instead of pills (#42).
- First run shows one setup line instead of empty boxes; load errors say
  what failed and what to do next (#43).
- Tablet: widgets fill every row; the qBittorrent table is readable at
  768px (#45, #8).
- New look: Atkinson Hyperlegible Next as the UI font (Inter removed),
  cyan as the default accent with lavender among the presets, a new logo
  colour, and the same colour square for each host in cards, tables and
  the host page (#46). Saved looks with the Inter font keep working.
- Sidebar footer in one line with the connection state and the version;
  quick links and widgets share the same Edit button (#47).

- README screenshots retaken with the new look (EN and IT).
- Orbitale is now public on GitHub. CI there publishes the image to
  `ghcr.io/xaer/orbitale`, and the READMEs, changelog and compose file point
  to GitHub instead of the private Forgejo instance.

### Fixed

- Server and network errors on the login and setup forms are translated
  (part of #7; messages from single integrations are still in English).

## [0.4.1] - 2026-12-01

### Fixed

- Icons for Immich, Home Assistant and Plex did not load: Dashboard Icons
  no longer has them. Orbitale now falls back to the selfh.st collection
  for any name Dashboard Icons lacks, in the integration catalog and for
  quick links. The READMEs take those three icons from selfh.st too.
- Integration catalog: Traefik, Caddy and Nginx Proxy Manager now say they
  show up on the Network page; Immich, Speedtest Tracker and Tailscale
  mention their panels on the Media and Network pages.

### Added

- "Built with AI" section in both READMEs, and rules for AI-assisted
  contributions in CONTRIBUTING.

### Changed

- README screenshots retaken from the current version (EN and IT), with
  real logos, plus new ones for Tailscale and the phone layout.

## [0.4.0] - 2026-12-01

### Added

- Media page: an Immich panel with photos and videos, library size split
  between photos and videos, the disk that holds it, space per user with
  their quota, background jobs (thumbnails, faces, smart search...) that are
  running, waiting, failed or paused, and a notice when Immich reports a
  newer release. A "Photos and videos" tile joins the page's KPIs. The data
  is served at `/api/v1/photos`.

## [0.3.1] - 2026-12-01

### Fixed

- CI: a release built the image twice, once for `master` and once for its
  tag, and the tag run could miss the `:X.Y.Z` and `:X.Y` image tags. CI now
  runs only for `master`; when the commit carries a `vX.Y.Z` tag, that run
  publishes `:X.Y.Z`, `:X.Y`, `:latest` and the commit hash.

## [0.3.0] - 2026-12-01

### Added

- Network page: a Tailscale panel with every device of the tailnet, online
  or last seen, Tailscale IP, OS, key expiry and client updates, plus counts
  of offline devices, keys expiring within 14 days and pending updates.
  Search appears above 8 devices. The data is served at `/api/v1/tailnets`.
- Network page: sections (traffic, internet, DNS, reverse proxies, VPN) with
  an index of chips on top that also shows proxy problems and offline
  devices. Links such as `/network#net-proxy` open on that section and keep
  it in view while panels above it load.

### Changed

- Reverse proxies (Traefik, Caddy, Nginx Proxy Manager) moved from the
  Services page to the Network page, with the "All / Problems" filter.
  Services keeps the Uptime Kuma monitors and a short summary listing only
  the sites with a problem, linking to the Network page.

## [0.2.1] - 2026-12-01

### Fixed

- Caddy: the integration failed to read any config where a `reverse_proxy`
  sets headers (`header_up`, `header_down`) or a `header` directive is used.

### Changed

- Caddy: the README and the wizard now suggest keeping the admin API on
  localhost and publishing a read-only site for Orbitale (GET only, two
  paths, Orbitale's address only). That site is not listed on the Services
  page.
- README: badges and a Releases section with the latest version, image tags
  and what "before 1.0" means.
- CI builds a release once: master and its tag are pushed together, and the
  run for `master` skips a tagged commit, so the tag run publishes `:X.Y.Z`,
  `:X.Y` and `:latest`.

## [0.2.0] - 2026-12-01

### Added

- Network page: a Speedtest Tracker panel with the latest download, upload
  and ping, averages and minimums over the range, failed and below-threshold
  tests, and charts for download, upload, and ping with jitter. The history
  is read from Speedtest Tracker itself (API v1 with a `results:read` token),
  so past tests show up right away. Ranges under 24 hours show the last 24
  hours, because tests are usually hourly.
- `GET /api/v1/speedtest/{instance}?range=7d`: the tests of an instance over a
  range, cached for a minute.

## [0.1.1] - 2026-12-01

### Fixed

- Speedtest Tracker: adding the integration failed with "parsing time …" on
  versions whose API sends dates as `2026-12-01 13:09:08` (no time zone).
  They are now read as UTC.

## [0.1.0] - 2026-12-01

First versioned release.

### Added

- Overview, Hosts, Containers, Services, Network and Media pages, with live
  updates over SSE and history in SQLite (raw, 1-minute and 1-hour rollups).
- Integrations configured from the UI, with a catalog that has logos, search
  and category filters:
  - Proxmox VE, Synology DSM, TrueNAS, Unraid, Portainer and Docker;
  - Uptime Kuma, Traefik, Caddy, Nginx Proxy Manager, AdGuard Home, Pi-hole
    and Tailscale;
  - Jellyfin/Emby, Plex, Sonarr/Radarr/Lidarr, qBittorrent and Transmission;
  - Home Assistant, Forgejo/Gitea, Immich, Speedtest Tracker and any JSON API.
- Widgets above the quick links: clock, weather, note, search, metric,
  embedded page and Values (readings from any integration).
- Quick links with automatic icons, drag and drop, and sizes.
- Optional agent. It reports the busiest processes, and the host page shows
  them over time.
- Customisable look (accent, font, corners, density), English and Italian UI,
  admin login, encrypted secrets and trusted CAs for private certificates.
- `GET /api/v1/version`, shown in the sidebar and in Settings.

### Fixed

- Values widget: a value an integration no longer reports (for example after
  renaming a repository in its settings) is now marked "No longer available"
  and can be removed from the list of chosen values.
- Widget and quick-link editing: the delete confirmation wraps inside its
  tile instead of spilling under the next one, and long names wrap.
- Phones: every page is reachable from the top navigation (Media and
  Integrations were off-screen).
- Phones: the host page no longer scrolls sideways.

[Unreleased]: https://github.com/XAER/orbitale/compare/v0.5.2...master
[0.5.2]: https://github.com/XAER/orbitale/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/XAER/orbitale/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/XAER/orbitale/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/XAER/orbitale/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/XAER/orbitale/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/XAER/orbitale/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/XAER/orbitale/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/XAER/orbitale/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/XAER/orbitale/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/XAER/orbitale/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/XAER/orbitale/releases/tag/v0.1.0
