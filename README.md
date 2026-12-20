<p align="center">
  <img src="./docs/brand-assets/yomuse-icon.svg" width="84" height="84" alt="YOMUSE Logo">
</p>

<h1 align="center">YOMUSE</h1>

<p align="center"><strong>你的私人云端影音殿堂 · Your Cloud Cinema, Orchestrated.</strong></p>

<p align="center">
  面向 NAS 的轻量一体化影视自动化与网盘 STRM / 302 播放中枢<br>
  Go + Rust WASM + SQLite · 单静态二进制容器（约 60 MB）· 桌面与移动端可用
</p>

<p align="center">
  <a href="https://github.com/yyhoworks/YoMuse/releases/latest"><img src="https://img.shields.io/github/v/release/yyhoworks/YoMuse?label=release&color=0284c7" alt="GitHub Release"></a>
  <a href="https://hub.docker.com/r/yyhoworks/yomuse"><img src="https://img.shields.io/docker/pulls/yyhoworks/yomuse?color=10b981&label=docker%20pulls" alt="Docker Pulls"></a>
  <a href="https://github.com/yyhoworks/YoMuse/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/yyhoworks/YoMuse/ci.yml?branch=main&label=CI" alt="CI Status"></a>
  <img src="https://img.shields.io/badge/platform-linux%2Famd64%20%7C%20arm64-334155" alt="Platforms">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-475569" alt="AGPL-3.0 License"></a>
</p>

<p align="center">
  <a href="#界面预览">界面预览</a> ·
  <a href="#核心能力">核心能力</a> ·
  <a href="#docker-compose-快速部署">快速部署</a> ·
  <a href="#环境变量说明">环境变量</a> ·
  <a href="#从源码构建">源码构建</a> ·
  <a href="https://github.com/yyhoworks/YoMuse/releases">版本下载</a>
</p>

---

**YOMUSE** 将「影视订阅 / PT 检索 / 自动整理」与「多网盘直连 STRM 生成 / 签名 302 播放 / Emby 延迟回收站」收敛到一个轻量单容器中。无需部署 Python 插件生态，也无需额外挂载 OpenList 或 CD2；基于 **Go + SQLite（零 CGO）** 与 **Rust WASM（`MoviePilot-Rust`）** 并发解析池，常驻内存约 `100 MiB`，Alpine 完整镜像仅约 `60 MB`，默认监听端口 **`8798`**。

---

## 界面预览

> 以下截图均来自脱敏 Demo 环境（暗房黑主题，系统同时提供「瑞士白」浅色主题与 4K 居中双胶囊布局）。

**运行总览仪表盘**：一屏掌握本地多卷存储环形图、片库统计、多网盘剩余容量与 302 命中率、流行推荐与追剧订阅进度、媒体库与入库趋势。

[![YOMUSE 运行总览仪表盘](./docs/images/dashboard.png)](./docs/images/dashboard.png)

| STRM 管理 · 规则与同步 | STRM 管理 · 302 播放与运行日志 |
| :---: | :---: |
| [![STRM 规则与同步](./docs/images/strm-rules.png)](./docs/images/strm-rules.png) | [![STRM 运行日志与 302 播放](./docs/images/strm-logs.png)](./docs/images/strm-logs.png) |
| 4 列 KPI 指标、多网盘筛选、定向目录 / 增量直出与高耗时操作折叠防误触。 | 4 视图日志中心（生成 / 302 播放 90s 连播聚合 / 实时终端 / 任务历史）。 |
| **原生工具箱（7 项内置自动化）** | **站点管理与流量统计** |
| [![原生工具箱](./docs/images/toolbox.png)](./docs/images/toolbox.png) | [![站点管理](./docs/images/sites.png)](./docs/images/sites.png) |
| 零 Python 插件开销，Go 原生运行保种安全清理、HR 自动打标、联动删与自动签到。 | 通用 NexusPHP 适配器与 Prowlarr 索引集成，支持流量、做种与签到统计。 |

---

## 核心能力

### 1. Rust WASM 识别 / 过滤 / RSS 解析核
- 通过 `wazero` 并发实例池零 CGO 运行 `MoviePilot-Rust`（`wasm32-wasip1`），内置规则引擎、自定义识别词缓存（支持远程识别词热同步）与 `category.yaml` 二级分类。
- 仅在规则 + 识别词 + TMDB 全失败时触发一次 OpenAI 兼容 LLM 结构化 JSON 兜底识别，兼顾准确度与极低成本。

### 2. 多网盘直连 STRM 与签名 302 播放
- 内置 `pkg/cloud`、`pkg/strm`、`pkg/playback`，直连 **115 网盘、移动云盘、夸克网盘、阿里云盘**。
- 支持全量、定向多目录、增量与试运行生成 STRM，同步字幕/NFO、缺失 STRM 修复、播放入口前缀迁移、多客户端 302 签名直连（按通道支持中转与链接缓存）。
- **Emby 延迟回收站联动删除**：接收 Emby 删片 Webhook，倒计时结束前支持一键撤销，仅延迟移入云端回收站，绝不永久删除云端原文件。

### 3. 7 项原生内置自动化工具箱（`/toolbox`）
- **保种安全清理**：双轨引擎（非 HR 完成后校验 `transfer_history` 已入库再按延迟清理 + HR 种子达标释放），内置 `mponly` / 排除标签 / 单次上限熔断与分组试运行预览。
- **下载自动标签**：推种全链路自动附加主标签、来源站点、媒体类型与 `HR` 标签。
- **批量替换 Tracker**：按规则一键批量替换 qBittorrent 做种队列中的 Tracker 域名或 Passkey。
- **Emby 联动删除**：独立 Webhook 密钥与延迟秒数配置，同步本地整理文件与云端回收站。
- **追剧保护助手**：自动执行长期无更新休眠、洗版单集转全季、卡死超时换源重搜、手动删种后自动补搜。
- **站点自动签到**：纯轻量 HTTP 每日签到，自动识别无签到页（HTTP 404）并支持按站一键忽略。
- **远程识别词同步**：定时拉取共享识别词并热加载至内置 WASM 引擎。

### 4. 安全与多用户治理（`v0.2.7+`）
- 完整多用户体系（兼容 MoviePilot `bcrypt` 与本地 `scrypt` 密码），支持从 MoviePilot v3 / YoLink 无损只读导入历史配置、账号与规则。
- 默认拒绝的管理员 RBAC 边界、多用户订阅读写归属隔离、服务端登出 JTI 吊销与滑动窗口登录防爆破限流。
- 站点 Cookie、下载器、媒体服务器、通知渠道与所有 API Key / 密码均采用 **AES-256-GCM 静态加密**落库（`enc:v1:`），旧版本数据库升级时通过 `schema_migrations` 自动平滑回填加密。

---

## Docker Compose 快速部署

提供 **Docker Hub** 与 **GHCR** 双镜像源（均包含 `linux/amd64` 与 `linux/arm64` 双架构）：

- Docker Hub：`yyhoworks/yomuse:latest`（或固定版本 `yyhoworks/yomuse:v0.2.7` / `yyhoworks/yomuse:0.2.7`）
- GHCR：`ghcr.io/yyhoworks/yomuse:latest`（或固定版本 `ghcr.io/yyhoworks/yomuse:v0.2.7`）

完整示例见 [`docker-compose.example.yml`](./docker-compose.example.yml)：

```yaml
services:
  yomuse:
    image: yyhoworks/yomuse:latest
    container_name: yomuse
    restart: unless-stopped
    ports:
      - "8798:8798"
    environment:
      - TZ=Asia/Shanghai
      - YOMUSE_ADDR=:8798
      - YOMUSE_DATA_DIR=/data
      - YOMUSE_BASE_URL=http://192.168.1.10:8798
    volumes:
      - ./data:/data
      - ./strm:/strm
      - /path/to/downloads:/downloads
      - /path/to/media:/media
```

启动服务：

```bash
docker compose up -d
docker compose logs -f yomuse
```

> **首次登录说明**：若未设置 `YOMUSE_ADMIN_PASSWORD`，首次启动会自动生成随机管理员密码并输出到容器日志（默认用户名 `admin`），登录后请在「设定 → 用户管理」中及时修改。

---

## 环境变量说明

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `YOMUSE_ADDR` | `:8798` | HTTP 服务监听地址与端口 |
| `YOMUSE_DATA_DIR` | `/data` | SQLite 数据库、密钥与运行状态持久化目录 |
| `YOMUSE_BASE_URL` | `http://127.0.0.1:8798` | 对外播放与 Webhook 基地址（用于生成 `.strm` 播放入口，请填 NAS 局域网或反代地址） |
| `YOMUSE_WEB_DIST` | `/app/web/dist` | 外置前端静态资源托管目录（支持 NAS 零重启热更新） |
| `YOMUSE_WASM_PATH` | `/app/dist/mp_core_wasm.wasm` | Rust WASM 解析内核路径 |
| `YOMUSE_ADMIN_USER` | `admin` | 首次初始化创建的超级管理员用户名 |
| `YOMUSE_ADMIN_PASSWORD` | 自动随机生成 | 首次初始化管理员密码（仅在空库首次启动时生效） |
| `TZ` | `Asia/Shanghai` | 容器时区（决定定时签到、日志与保种统计时间） |

健康检查端点：`GET /healthz`（返回 `{"ok":true,"version":"...","wasm_loaded":true}`）。

---

## 从源码构建

> 克隆时请附带 `--recursive` 拉取 `third_party/MoviePilot-Rust` 子模块。

1. **编译 Rust WASM 内核**（需安装 `wasm32-wasip1` 目标）：
   ```bash
   rustup target add wasm32-wasip1
   cargo build --manifest-path rust/mp-core-wasm/Cargo.toml --release --target wasm32-wasip1
   mkdir -p dist
   cp rust/mp-core-wasm/target/wasm32-wasip1/release/mp_core_wasm.wasm dist/mp_core_wasm.wasm
   ```
   Windows PowerShell 可直接运行：
   ```powershell
   powershell -ExecutionPolicy Bypass -File scripts/build-wasm.ps1
   ```
2. **构建前端**：
   ```bash
   cd web && npm ci && npm run build && cd ..
   ```
3. **测试与编译 Go 后端**：
   ```bash
   go vet ./...
   go test -v ./... -count=1
   go build -o dist/yomuse ./cmd/yomuse
   ```

---

## 许可与致谢

本项目采用 [GNU AGPL-3.0](./LICENSE) 许可协议开源。

- 识别、过滤与 RSS 解析内核以子模块方式引用 [MoviePilot-Rust](https://github.com/jxxghp/MoviePilot-Rust)（GPL-3.0-or-later）。
- 前端底座精简改编自 [MoviePilot-Frontend](https://github.com/jxxghp/MoviePilot-Frontend)（MIT License），保留原作者版权声明与致谢。
- 多网盘、STRM 与 302 播放内核（`pkg/cloud`、`pkg/strm`、`pkg/playback`）源自 `YoLink`（AGPL-3.0）。
- 中文字体分片包 `harmonyos-sans-sc-webfont-splitted` 封装自华为 HarmonyOS Sans 字体，字体本体遵循 [HarmonyOS Sans Fonts License Agreement](https://developer.huawei.com/consumer/cn/doc/design-guides/font-0000001828772001)。
