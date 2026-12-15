# YoMovie 前端精简版 `/api/v1/*` 契约清单

> 由 `web/src`（基于 `MoviePilot-Frontend` v3.3.5 剪枝版 + `strm.vue`）自动扫描整理，供 Phase 1 Go 后端按模块逐批实现。

## 1. 认证与系统基础（Batch 1）
- `POST /api/v1/login/access-token` · `GET /api/v1/user/current`
- `GET /api/v1/system/global` · `GET/POST /api/v1/system/setting/*` · `GET /api/v1/system/env` · `GET /api/v1/system/logging` · `GET /api/v1/system/scheduler` · `POST /api/v1/system/runscheduler`
- `GET /api/v1/system/name_test` · `POST /api/v1/system/rule_test`（直连 `internal/mpcore` WASM 引擎）
- `GET /api/v1/dashboard/{statistic,storage,downloader,cpu,memory,schedule,processes,recent_imports}`
- `GET/POST /api/v1/user/config/{key}`（保存桌面/平板/手机三端 GridStack 仪表盘布局与开关）

## 2. 探索发现与搜索（Batch 2）
- `GET /api/v1/recommend/{source}` · `GET /api/v1/discover/{source}`（TMDB + 豆瓣 + 腾讯/芒果/B站/咪咕 4 个轻量片单源）
- `GET /api/v1/media/{id}` · `GET /api/v1/media/search` · `GET /api/v1/media/recognize`
- `GET /api/v1/search/title` · `GET /api/v1/search/media/{id}` · `GET /api/v1/search/last`（对接 Prowlarr Torznab + 直连 7 站 RSS + WASM 过滤排序）

## 3. 订阅与站点管理（Batch 3）
- `GET/POST/PUT/DELETE /api/v1/subscribe/` · `GET /api/v1/subscribe/calendar` · `POST /api/v1/subscribe/search/{id}`
- `GET/POST/PUT/DELETE /api/v1/site/` · `GET /api/v1/site/test/{id}` · `GET /api/v1/site/statistic` · `POST /api/v1/site/signin`（薄通用 NexusPHP + CookieCloud）

## 4. 下载管理、媒体整理与文件管理（Batch 4）
- `GET /api/v1/download/` · `POST /api/v1/download/` · `GET /api/v1/download/start/{hash}` · `GET /api/v1/download/stop/{hash}` · `DELETE /api/v1/download/{hash}`
- `POST /api/v1/download/tracker-replace`（内置 `TrackerEditor`） · `POST /api/v1/download/clean-seeding`（内置 `QBAutoClean` + HR 锁）
- `GET/DELETE /api/v1/history/transfer` · `POST /api/v1/transfer/manual`（硬链/复制/移动/软链 + 手动识别 + 单次 LLM 兜底）
- `POST /api/v1/storage/list` · `POST /api/v1/storage/mkdir` · `POST /api/v1/storage/rename` · `POST /api/v1/storage/delete`（统一本地盘 + 四大网盘文件管理）

## 5. 网盘与 STRM 302（Phase 1 第 2 步接入 YoLink 共享 3 包）
- `GET /api/v1/strm/overview`（账号/规则/任务进度/联动删除队列）
- `POST /api/v1/strm/generate`（全量 / 增量 / 试生成预览）
- `POST /api/v1/strm/generate-dir`（指定网盘目录生成 STRM）
- `POST /api/v1/strm/cancel` · `POST /api/v1/strm/retry-failed`
- `POST /api/v1/strm/repair` · `POST /api/v1/strm/migrate-prefix`
- `POST /api/v1/strm/linked-delete/{id}/undo` · `POST /api/v1/strm/diagnose`
- `GET /play/{token}`（继承 YoLink 签名密钥的 302 播放入口）
