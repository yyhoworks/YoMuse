# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

- **Primary users**: Personal and family NAS self-hosters who maintain private media libraries (Emby/Jellyfin + qBittorrent + PT/RSS + Chinese cloud drives) and want a single low-footprint console to replace heavyweight multi-container stacks.
- **Usage pattern**: Desktop browser is the primary operational workstation (configuring rules, inspecting logs, managing STRM/transfers, reviewing storage and 302 health); mobile browser / PWA is a secondary companion surface for quick status checks, subscription additions, and search on the go.
- **Secondary audience**: Future open-source self-hosting NAS community users deploying via Docker Compose or prebuilt binaries.

## Product Purpose

YOMUSE consolidates media discovery, subscription tracking, PT/RSS matching, qBittorrent automation, local/cloud library organization, multi-cloud STRM generation, signed 302 playback routing, and safe Emby linked deletion into one single-binary Go + SQLite container. Success means a NAS owner can run all four unattended automation loops reliably at low RAM/CPU footprint while quickly diagnosing media, download, storage, or 302 playback status in seconds.

## Positioning

Unlike multi-service media stacks that require running MoviePilot alongside separate cloud-drive STRM/302 bridges and heavy Python/PostgreSQL runtimes, YOMUSE compiles upstream media recognition (`MoviePilot-Rust`) into an in-process zero-CGO `wazero` WASM pool inside a single ~60 MB Go + SQLite container, with native multi-cloud STRM/302 playback and delayed cloud recycle-bin protection (never permanently deleting cloud files) built in.

## Operating Context

- **Deployment**: Self-hosted Docker container or single static binary on Linux/Synology NAS, accessed over LAN or private reverse proxy; zero external CDN dependencies (all assets and fonts bundled locally).
- **Connected ecosystem**: qBittorrent, Emby, Prowlarr (Torznab), direct RSS / NexusPHP PT sites (with CookieCloud sync), TMDB + public Chinese streaming lists, and multi-cloud storage (115, 139/China Mobile Cloud, Quark, Aliyun Drive).
- **Migration path**: Supports lossless read-only import from MoviePilot v3, YoLink, and Muvyo configurations so users can run side-by-side and validate before cutting over production STRM rules.
- **Daily rituals**: Checking dashboard KPIs, storage volumes, cloud quotas, active downloads, and chase-series progress; triggering or verifying incremental/targeted STRM tasks; adding or refreshing subscriptions; inspecting transfer history and fixing failed scrapes.

## Capabilities and Constraints

- **Confirmed scope boundaries**:
  - Explicitly does **not** include a cloud-drive upload subsystem.
  - Explicitly does **not** introduce OCR or headless-browser (Playwright) site scraping.
  - Emby linked deletion always uses delayed recycle-bin protection for cloud drives and never issues permanent cloud deletes.
  - Navigation is fixed to 3 groups / 9 primary items (`仪表盘`；`影视与订阅`：`探索发现`、`订阅管理`；`整理与网盘`：`下载管理`、`媒体整理`、`文件管理`、`STRM 与播放`；`系统`：`站点管理`、`设定`).
- **Binding interaction & scope decisions**:
  - System settings page (`/setting`) UI is intentionally frozen for now (maintain API contract compatibility and zero 404s; do not redesign).
  - Global modal policy: no right-hand slide-out drawers; use centered modals consistently.
  - Dashboard layout policy: adaptive constrained row layout with zero-bar ("Scheme 3") data cards; no free-form drag-resize grids (GridStack retired) and no floating control bars.
  - Open-source compliance: AGPL-3.0 overall, preserving MoviePilot-Rust (GPL-3.0), MoviePilot-Frontend (MIT), and YoLink (AGPL-3.0) attributions; zero real private IPs, domains, PT site names, or credentials anywhere in the repo.
- **Open / undecided product facts**:
  - Timing of formal production cutover from MoviePilot v3 / YoLink (currently keeping imported STRM rules paused until explicitly enabled by the user).
  - Scope and schedule for cleaning up legacy upstream `plugin` / `workflow` TypeScript debt in `web/`.

## Brand Commitments

- **Display brand name**: Always render in uppercase as `YOMUSE` across all UI copy, page titles, PWA metadata, and user-facing backend labels (repository/Go module path `github.com/yyhoworks/YoMuse` excepted).
- **Locked identity assets**: `Swiss Columns` 4-column app icon and `YOMUSE Wide` pure SVG vector wordmark (`docs/brand-assets/`), rendered via inline SVG rather than system fallback fonts.
- **UI voice & chrome rules**: Concise Chinese operational copy (with clear English technical terms where standard, e.g., `STRM`, `302`, `HDR10+`, `REMUX`), zero Emoji in UI chrome, no fabricated metrics or marketing claims.

## Evidence on Hand

- **Design system & manual**: `DESIGN.md` and `docs/vi-manual.html` (note: `DESIGN.md` requires sync with `v0.2.3` dashboard layout and uppercase `YOMUSE` naming).
- **Brand vector assets**: `docs/brand-assets/` (`yomuse-wordmark-wide.svg`, `yomuse-wordmark-wide-pure.svg`, horizontal lockups).
- **Shipped web surfaces**: `web/src/pages/dashboard.vue`, `web/src/pages/strm.vue`, `web/src/pages/login.vue`, `web/src/layouts/default/components/DefaultLayout.vue`, plus retained MP3 operational views under `web/src/views/`.
- **Absences**: No public marketing landing page, no customer testimonials, no third-party performance benchmarks beyond observed local container footprint (~60 MB image, ~100 MiB RAM). Future work must not fabricate any of these.

## Product Principles

1. **Operate-first clarity**: Every operational screen should surface real status, bottlenecks, and failures at a glance without decorative clutter or progress-bar noise.
2. **Safe by default**: Destructive actions (torrent auto-clean, linked deletion, STRM regeneration) must expose clear guardrails, previews, and reversible states.
3. **Single-container discipline**: Keep the frontend, styling, and dependencies lean and offline-self-contained; retire replaced code and libraries immediately instead of running dual tracks.
4. **Honest data, never decoration**: Show real volume, quota, Emby, and pipeline states with tabular numeric precision; never pad empty states with fake demo telemetry.
5. **Respect incumbent workflows**: Preserve familiar operational muscle memory for NAS users migrating from MoviePilot v3 while elevating YOMUSE-native surfaces (`dashboard`, `strm`, shell).

## Accessibility & Inclusion

- Primary dark theme (`暗房黑`) and light theme (`瑞士白`) must both maintain WCAG AA+ text contrast, clear focus states, and full `prefers-reduced-motion` support.
- Must remain operable on both desktop monitors and mobile viewports (PWA / responsive layout) without clipped controls or horizontal scroll traps.
