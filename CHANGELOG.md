# Changelog

All notable changes to **YoMuse** are documented in this file.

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
