# Changelog

All notable changes to **YoMuse** are documented in this file.

## [v0.2.2] - 2026-12-16

### Added
- **站点完整契约对齐 MoviePilot v3**（`internal/store/store.go`、`internal/site/site_data.go`、`internal/site/cookiecloud.go`）：新增 `site_userdata`、`site_statistics`、`site_icons` 三张持久化表，完整实现站点最新流量（上传/下载/分享率/做种/魔力）、连通性与延迟原子统计、Base64 站点图标、`POST /api/v1/site/userdata/{id}` 实时抓取刷新、站点布尔/整数双兼容编解码（`FlexBoolInt`）及显式空值清空字段支持。
- **多源媒体详情、演职员与无 Key 搜索回退**（`internal/discover/media_detail.go`、`internal/discover/media_credits.go`）：原生支持豆瓣 Rexxar 与 Bangumi 媒体详情及演职员表、TMDB 演职员/相似推荐/剧集分季详情与批量本地订阅状态查询（`POST /api/v1/media/status`），未配置 `TMDB_API_KEY` 时全局搜索自动回退豆瓣源。
- **首页仪表盘优化方案交互稿**（`docs/dashboard-layout-proposals.html`）：提供零外部 CDN、支持暗房黑/瑞士白双主题切换的 3 套 12 列齐平对比方案。

### Fixed
- **首页仪表盘齐平重构与顶栏防裁切**：修正固定顶栏下内容区顶部留白（`5.25rem`），落地 12 列严丝合缝三层默认布局（升级缓存键 `YM_DASHBOARD_GRID_LAYOUT_V2` 并无损迁移旧档位卡片显示偏好 `enabled`）；修复后台任务卡片空白（`transfer/queue/page` 补齐 `items`）及左下角引擎状态栏内存字节换算错误。
- **系统信息与下载器剩余空间修复**：`GET /api/v1/dashboard/system` 对齐输出 `hostname`、`operating_system`、`runtime`、`version`（前端同步加 `NaN` 防护）；qBittorrent `Stats()` 升级为流式解析 `/api/v2/sync/maindata?rid=0` 的 `server_state`，大保种量下仍准确输出 `free_space_on_disk` 与累计流量。
- **豆瓣轮播图与媒体详情 500 修复**：`internal/system/imgproxy.go` 自动将 `img9.doubanio.com` 切至同源镜像 `img1.doubanio.com`，启用 HTTP/2 与移动端 UA / `m.douban.com` Referer 并拒绝非图片反爬响应；修复 `media/{id}` 跨源误解析与豆瓣国家字段类型不匹配。
- **前端源头剪枝与全站零 404**：彻底关闭音乐模块（`MUSIC_ENABLE: false`、媒体统计铺满 3 列），从 `dashboard.vue`、`SearchBarDialog.vue`、`QuickAccess.vue`、`SubscribeListView.vue`、`AccountSettingSystem.vue`、`useModuleCatalog.ts` 与 `App.vue` 源头剪除插件/Agent/MCP/动态模块幽灵请求并退役后端对应假空桩；移除侧边栏导航数字角标；修复按媒体删除订阅的跨源隔离与第 0 季（特别篇）精确删除。

## [v0.2.1] - 2026-12-16

### Added
- **SSRF 安全图片代理与缓存接口**（`GET /api/v1/system/img/{cache}`、`GET /api/v1/system/cache/image`）：支持 TMDB、豆瓣（自动带 `Referer`）、Bangumi、Emby 及自定义 `TMDB_IMAGE_DOMAIN` 白名单与 `PROXY_HOST` 代理，拦截内网地址与超大截断响应，全站订阅与历史海报直出。
- **免 API Key 探索发现与推荐榜单实时源**（`internal/discover/public_feeds.go`）：内置豆瓣 Rexxar 热门影剧/动画/口碑榜与 Bangumi 每日放送分页接口（带内存缓存），未配置 `TMDB_API_KEY` 时探索发现与推荐榜单仍可即开即用。
- **Linux 宿主机实时硬件采集**（`internal/dashboard/metrics_linux.go`）：仪表盘存储空间、宿主机内存占用（`used`/`cached`/`available`/`total`）与 CPU 占比接入真实 `/proc` 与 `statfs` 采样，媒体统计新增近 30 天电影/剧集增量。

### Fixed
- **恢复 MP3 风格 12 列 GridStack 可拖拽仪表盘**：恢复存储空间、媒体统计、网盘与 302 健康（`CloudStrmCard`）、实时速率、后台任务、最近入库、内存/CPU 曲线、快捷操作、系统信息与影视推荐等 16 张可自定义卡片，同步退役临时替换的 `DashboardPosterWall.vue` 与 `DashboardPipelinePanel.vue`。
- **媒体整理历史完整度与倒序修复**：数据库新增 `src_storage`、`dest_storage`、`file_size`、`category` 与原始 `created_at` 时间戳，MP3 PostgreSQL / SQLite 导入与幂等回填均保留原始存储/体积/时间/海报（不再覆写已有云盘存储字段），列表按最新整理时间倒序展示，季集格式统一为 `S01E194`。
- **站点管理元数据联通与接口补齐**：`internal/site` 统一兼容 `import-mp3` 写入的 `site_meta:<id>`（恢复全部导入站点的 `url`/`domain`/`cookie`/`ua`），实现站点优先级持久化、统计缓存与 `icon`/`userdata/latest` 路由，跳过 Prowlarr 索引器避免误触发 NexusPHP 签到。
- **分类策略与设置页兼容修复**：修复暗房黑模式下 `.app-card-colorful` 变白底、顶部 Tab 显示 `settingTabs.notification.title`、遗留 `GithubTokenPrompt` 弹窗、`MediaClassificationPolicy` 保存后被覆盖以及 `media/category`、`media/mapping`、`mediaserver/*` 404 问题。

## [v0.2.0] - 2026-12-16

### Added
- **数据迁移中心（Web UI + HTTP API + CLI）**：在「设定 → 数据迁移」与「STRM 与播放 → 数据迁移」双入口提供统一可视化迁移工作台，全线支持「先试运行预览（Dry-Run）」与幂等无损写入。
- **MoviePilot v3 全量无损导入**（`POST /api/v1/migrate/mp3`、`yomuse import-mp3`）：支持直传 SQLite `user.db`、PostgreSQL 只读导出 JSON 快照（界面内置一键复制只读导出命令），并可选附带 `app.env` 与 `category.yaml`；单事务原子写入，自动提取 `QB_*` / `EMBY_*` 扁平配置并去重迁移整理历史。
- **YoLink 100% 无损导入**（`POST /api/v1/migrate/yolink`、`yomuse import-yolink`）：支持上传 `.zip` / `.tar.gz` 数据目录归档或分别选择 `strmlink.db` + `credentials.key` + `playback.key`，按 AES-256-GCM 原生解密网盘凭据并无损迁移规则与媒体索引；支持热切换继承 `playback.key`（失败自动双向回滚，保持旧 STRM 签名直接可用）。
- **Muvyo 数据库与原地 STRM 双模式迁移**（`POST /api/v1/migrate/muvyo`、`yomuse import-muvyo`）：支持从 `115_files.db` 无损导入 115 / 移动云盘 / 夸克 / 阿里云盘账号骨架、STRM 目录规则与 `strm_records` + `file_info` 索引；同时提供本地 `.strm` 目录扫描与原地重写，将 `/redirect?storage=...&path=...` 幂等转换为 YoMuse 签名 `/play/{id}?k={sig}` 链接。

## [v0.1.0] - 2026-12-15

### Added
- **一体化 Go + SQLite + Rust WASM 架构**：单静态零 CGO 二进制容器（镜像约 60 MB，常驻内存约 100 MiB），通过 `wazero` 4-Worker 实例池嵌入 `MoviePilot-Rust`（`wasm32-wasip1`）实现高性能中文片名识别、规则过滤与 RSS 解析，支持 OpenAI 兼容 LLM 兜底识别。
- **仓内自包含多云网盘与 STRM/302 中枢（`pkg/cloud`、`pkg/strm`、`pkg/playback`）**：内置 115、移动云盘、夸克、阿里云盘通道，支持全量 / 指定目录 / 增量 / 试生成 STRM、缺失修复、前缀迁移、签名 302 直链/中转播放与 302 链路诊断。
- **4 条无人值守后端自动化闭环**：
  1. **qBittorrent 完工自动整理 + Emby 局部刷新**：严格校验完工/做种状态，支持硬链/复制/移动、字幕跟随、NFO 刮削与 `category.yaml` 二级分类，回调 Emby 局部刷新。
  2. **RSS 自动匹配订阅推送 + 新建订阅异步首搜**：定时轮询直连 RSS 经 WASM 解析与规则过滤/排序推送至 qB，新建活跃订阅自动触发有界异步首搜。
  3. **Emby 删除 Webhook + 延迟回收站联动删除**：接收 Emby 删除事件进入可撤销延迟队列，云端仅移入回收站（绝不永久删除），本地同步清理伴随 NFO/字幕与空目录并防止自动重导入。
  4. **订阅助手增强策略**：内置洗版单集转全季（`promote_full_season`，区分多集区间包）、卡死换源重搜、删种补搜（含 qB 离线保护）与长期无更新自动休眠。
- **Swiss Columns VI v1.0 前端设计系统**：暗房黑（默认）/ 瑞士白双主题 `--ym-*` 语义 Token、定版 `04 · YOMUSE Wide` 纯 SVG 字标、本地打包 `Inter` + `JetBrains Mono`（零外部 CDN）、208px 3 组 9 项紧凑导航栏、Section 06 仪表盘与 STRM 统一工作台。
- **迁移工具与开源发布流水线**：内置 `import-mp3` 快照迁移与旧库 `yomovie.db -> yomuse.db` 自动迁移；新增公开仓 GitHub Actions CI（WASM + Go 全量测试 + 前端构建）与 tag 自动构建发版（多平台二进制压缩包 + GHCR 多架构镜像）。
