# YOMUSE Design System — Swiss Columns VI v1.0

> **Single Source of Truth** for all visual identity, tokens, icons, motion, and Web Console UI in this repository.
> Interactive visual manual: [docs/vi-manual.html](./docs/vi-manual.html)

---

## 1. Brand Identity & Aesthetic Direction

- **Display Brand Name**: `YOMUSE`（全站界面文案、页面标题、PWA 清单与后端界面展示字段统一使用全大写 `YOMUSE`；仅代码仓库与 Go 模块路径保留 `YoMuse`）。
- **Locked Wordmark**: **`04 · YOMUSE Wide`**（暗房映厅宽字距 · 全大写精密硬件铭牌纯 SVG 矢量字标，见 [docs/brand-assets/yomuse-wordmark-wide.svg](./docs/brand-assets/yomuse-wordmark-wide.svg) 与纯单色版 [yomuse-wordmark-wide-pure.svg](./docs/brand-assets/yomuse-wordmark-wide-pure.svg)）。严禁使用系统字体（如微软雅黑）渲染品牌字标。
- **Positioning**: *你的私人云端影音殿堂 / Your Cloud Cinema, Orchestrated.*
- **Visual Philosophy**: **Swiss Precision × Cinema Darkroom** (Dieter Rams / Massimo Vignelli minimalism) — crisp `1px` structural hairlines, disciplined surface elevation, tabular metrics, zero purple/blue gradient bloat, zero decorative gradient text, zero thick (>1px) side-tab accent borders, zero Emoji in UI chrome.

---

## 2. Logo & Wordmark System (`Swiss Columns` + `YOMUSE Wide`)

### 2.1 App Icon (`Swiss Columns`, 64×64 Grid)

- **Container**: Squircle `x="4" y="4" width="56" height="56" rx="15"`, fill `#111318`, stroke `rgba(255,255,255,0.16)` (`1.5px`).
- **4 Vertical Columns** (`width="6.5"`, `rx="3.25"`, bottom aligned at `y="46"`, pitch `10u`, gap `3.5u`):
  1. **Col 1 — Scraping / Archive**: `x="13.75" y="18" height="28"` · Dark `#f5f5f7` / Light `#111318` (Titanium Light)
  2. **Col 2 — Indexing / Queue**: `x="23.75" y="24" height="22"` · Dark `#94a3b8` / Light `#64748b` (Mist Silver)
  3. **Col 3 — Cloud / STRM**: `x="33.75" y="24" height="22"` · Dark `#34d399` / Light `#10b981` (Emerald Link)
  4. **Col 4 — 302 Playback**: `x="43.75" y="28" height="18"` · Dark `#38bdf8` / Light `#0284c7` (Signal Cyan)
- **Signal Dot**: `cx="47" cy="20.5" r="3.4"` above Col 4 · Dark `#38bdf8` / Light `#0284c7`.

### 2.2 Locked Wordmark (`YOMUSE Wide`, `viewBox="0 0 224 32"`)

- **Asset Files**:
  - Wordmark (with precision signal square): `docs/brand-assets/yomuse-wordmark-wide.svg`
  - Wordmark (pure monochrome): `docs/brand-assets/yomuse-wordmark-wide-pure.svg`
  - Horizontal Lockup (Dark / Light): `docs/brand-assets/yomuse-lockup-horizontal-dark.svg`, `docs/brand-assets/yomuse-lockup-horizontal-light.svg`
- **Recommended Scale**:
  - Sidebar (`208px` rail): Icon `26px` + Wordmark height `13.5px`, gap `9px`
  - Login Hero (`login.vue`): Icon `52px` + Wordmark height `21px`, vertical stack gap `14px`
- **Canonical Inline SVG** (`BrandLogo.vue` MUST render these exact vector paths):
  ```xml
  <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 224 32" fill="none" role="img" aria-label="YOMUSE">
    <path d="M2 2 H7.2 L14.2 14.4 L21.2 2 H26.4 L16.5 18.4 V30 H11.9 V18.4 Z" fill="currentColor"/>
    <circle cx="45.0" cy="16.0" r="12.15" stroke="currentColor" stroke-width="4.2"/>
    <path d="M73.5 30 V2 H78.0 L88.0 19.2 L98.0 2 H102.5 V30 H98.9 V8.6 L89.5 24.4 H86.5 L77.1 8.6 V30 Z" fill="currentColor" opacity="0.90"/>
    <path d="M117.2 2 V18.2 C117.2 24.3 121.0 28.35 127.0 28.35 C133.0 28.35 136.8 24.3 136.8 18.2 V2" stroke="currentColor" stroke-width="3.7" stroke-linecap="butt" opacity="0.90"/>
    <path d="M170.6 7.5 C169.0 4.7 166.2 3.65 162.4 3.65 C157.4 3.65 154.2 6.0 154.2 9.6 C154.2 13.2 157.8 14.5 162.8 15.6 C168.0 16.7 171.8 18.3 171.8 22.4 C171.8 26.4 168.0 28.4 162.6 28.4 C158.4 28.4 155.2 27.0 153.4 24.2" stroke="currentColor" stroke-width="3.7" stroke-linecap="butt" opacity="0.90"/>
    <path d="M206.8 3.85 H189.6 V28.15 H207.2 M189.6 15.7 H204.2" stroke="currentColor" stroke-width="3.7" stroke-linecap="butt" stroke-linejoin="miter" opacity="0.90"/>
    <rect x="215.6" y="24.6" width="5.4" height="5.4" rx="1.6" fill="var(--ym-primary, #38bdf8)"/>
  </svg>
  ```
- **Variants & Hard Rules (Don'ts)**:
  - `main`: Dark squircle app icon (Favicon, PWA, sidebar header, dark surfaces).
  - `symbol`: Light-adapted columns (light theme surfaces, light headers).
  - `mono`: Monochrome `#ffffff` (watermarks, overlays on busy posters).
  - Never stretch, skew, reorder columns (`White → Silver → Emerald → Cyan`), drop the icon signal dot, add outer neon glow, or substitute system text for the SVG wordmark.

---

## 3. Color Tokens (`--ym-*`)

All components MUST consume semantic CSS variables (`--ym-*`). Hardcoded hex values in business components are prohibited.

| Token | Dark · 暗房黑 (Default) | Light · 瑞士白 | Usage |
| :--- | :--- | :--- | :--- |
| `--ym-bg` | `#0b0d11` | `#f5f6f8` | App canvas background |
| `--ym-bg-subtle` | `#101319` | `#eceff3` | Sidebar / secondary rail |
| `--ym-surface` | `#141821` | `#ffffff` | Primary card / panel |
| `--ym-surface-2` | `#1b202c` | `#f2f4f7` | Elevated control / input / chip |
| `--ym-surface-hover` | `#212836` | `#e8ecf2` | Interactive hover surface |
| `--ym-ink` | `#f5f5f7` | `#111318` | Primary text (WCAG AA+) |
| `--ym-ink-secondary` | `#c4ccd9` | `#374151` | Secondary body copy |
| `--ym-ink-muted` | `#8892a4` | `#64748b` | Captions, metadata, labels |
| `--ym-border` | `rgba(255,255,255,0.09)` | `rgba(15,23,42,0.09)` | Default 1px structural hairline |
| `--ym-border-strong` | `rgba(255,255,255,0.18)` | `rgba(15,23,42,0.18)` | Focused / emphasized border |
| `--ym-primary` | `#38bdf8` | `#0284c7` | Primary CTA, active focus, 302 signal |
| `--ym-primary-ink` | `#07131a` | `#ffffff` | Foreground text on `--ym-primary` |
| `--ym-primary-soft` | `rgba(56,189,248,0.14)` | `rgba(2,132,199,0.12)` | Active nav pill / soft tag fill |
| `--ym-success` | `#34d399` | `#059669` | Cloud/STRM healthy, 302 ready |
| `--ym-warning` | `#f59e0b` | `#d97706` | Pending scrape, rate limit, caution |
| `--ym-danger` | `#ef4444` | `#dc2626` | Transfer failure, error, destructive |
| `--ym-glass` | `rgba(20,24,33,0.78)` | `rgba(255,255,255,0.82)` | Sticky topbar backdrop (`blur(16px)`) |

---

## 4. Typography, Geometry & Motion

- **UI Sans**: `"Inter", "HarmonyOS Sans SC", -apple-system, BlinkMacSystemFont, "SF Pro Display", "PingFang SC", "Noto Sans SC", "Microsoft YaHei UI", system-ui, sans-serif` (locally bundle `Inter` 400–700 + `HarmonyOS Sans SC` unicode-range split 400–700 in `web/` with `cv02/cv03/cv04/cv11` features so Windows never falls back to Microsoft YaHei and renders crisp 500 Medium weight on dark surfaces).
- **Mono**: `"JetBrains Mono", ui-monospace, "SF Mono", "Cascadia Code", Consolas, monospace` — used for paths, TMDB IDs, resolutions (`4K REMUX`), 302 status, and timestamps.
- **Numeric Discipline**: All KPIs, counts, file sizes, transfer speeds, and latency values MUST apply `font-variant-numeric: tabular-nums`.
- **Radius Ladder**:
  - Inputs / Buttons / Nav items: `10px`
  - Standard cards / Panels: `14px`–`16px`
  - Centered Modals / Dialogs: `22px` (`--ym-radius-modal`; global no right-hand slide-out drawers)
  - Status badges / Pills: `999px`
- **Focus & Motion**:
  - Keyboard focus: all interactive buttons, switches, tabs, and links MUST render a clear `2px solid var(--ym-primary)` `:focus-visible` ring (`outline-offset: 2px`); never suppress focus rings without an equivalent high-contrast indicator.
  - Standard micro-transitions: `150ms`–`220ms`, easing `cubic-bezier(0.22, 1, 0.36, 1)` (compositor-safe properties only; avoid transitioning `padding`/`margin`/`width` layout properties).
  - **Swiss Columns Pulse Loader**: Animated 4-bar wave + pulsing signal dot replaces generic spinners for splash, page loading, and inline background status pills.
  - Always respect `@media (prefers-reduced-motion: reduce)`.

---

## 5. Web Console Layout Rules (`v0.2.3+`)

1. **Sidebar Rail (`208px` desktop)**: Crisp `1px` right border (`--ym-bg-subtle`), Swiss Columns logo + locked SVG Wordmark at top, 3-group 9-item navigation (`仪表盘` / `影视与订阅` / `整理与网盘` / `系统`), restrained numeric pills only for live backlog, and compact bottom Engine Status card (`单容器引擎 ONLINE · RAM · 4 通道`).
2. **Topbar & Modal Discipline**: Page title on left, compact `⌘K` search, theme switcher (`暗房黑 / 瑞士白`), and icon-only page actions (e.g., Dashboard sort toggle & config modal trigger) on right. All dialogs and editors use **centered modals (`22px` radius)**; right-hand slide-out drawers are prohibited globally.
3. **Adaptive Zero-Bar Dashboard (Scheme 3)**: Constrained row-based adaptive layout with curated presets, whole-row reordering, keyboard/drag in-row card swapping, and grouped card toggles in a centered modal (GridStack free-form drag-resize grids and floating control bars are permanently retired). Data cards adopt zero-bar typography: 84px SVG storage ring + multi-volume capsules, pure typographic dual-column multi-cloud 302 quota tiles, and bar-free chase-series / scheduler lists.
4. **STRM & Playback Workbench (`/strm`)**: 4-column Swiss Columns KPI strip (`STRM 索引` · `302 命中` · `在线网盘` · `待删队列`), 3-segment tabs (`规则与同步` / `网盘与 302` / `维护与回收站`), visual multi-directory cloud picker with output path preview, full-scan anti-risk guardrail, destructive delete confirmation dialogs, and Emby delayed cloud recycle-bin management.
5. **System Settings (`/setting`)**: Intentionally kept in its existing layout to guarantee MP3 v3 API compatibility and zero 404 regressions until explicitly scheduled for redesign.
