# Changelog

All notable changes to **YoMuse** are documented in this file.

## [v0.7.4] - 2026-12-24

### Fixed
- **订阅推种安全边界与优先级排序防爆盘修复**（`internal/indexer/{indexer,rules_eval_test}.go`、`internal/subscribe/{safety,safety_test,subscribe,rss_match,actions,media_handlers,schedule,subscribe_test}.go`）：
  - 修复 `TorrentsPriority` 中 `"torrent"` 规则误按体积字节排序而非优先规则命中顺序排序的问题：在 `SearchResult` 新增 `PriOrder` 并提炼共享排序函数 `SortByPriorityKeys`，同步退役 `rss_match.go` 内的重复排序实现。
  - 新增单订阅在途搜索取消与推种前活性守卫：删除或暂停订阅时即时取消活跃搜索 `context`；所有推送路径（初始搜索、手动触发、定时与 RSS 匹配）在推种前二次校验数据库存活状态且拦截已暂停（`state='S'`）订阅；`recordSubmittedTorrent` 增加 `WHERE EXISTS` SQL 守卫杜绝删订后残留孤儿记录；`SUBSCRIBE_MODE=off` 时新建订阅跳过异步初始搜索。
  - 新增单季订阅跨季合集与 `S00` 特别篇拦截（`matchesSubscribedSeason`），精确拦阻 `S01-S05`、`S01-05`、`Season.1-5`、`第1-5季`、`Complete Series`、`全5季` 等跨季合集包误推。

### Changed
- **前端界面文字系统性减噪与按需帮助组件落地**（`DESIGN.md`、`web/src/components/YmHelpTip.vue` 及工具箱、STRM、系统设定与编辑弹窗共 36 个前端文件）：
  - 新增统一按需帮助气泡组件 `YmHelpTip.vue`，并在 `DESIGN.md` 第 5 节确立前端文案降噪与帮助气泡使用规范。
  - 瘦身工具箱首页 6 张内置工具卡及 QB 任务管家、追剧保护助手、站点自动签到、Emby 联动删除、远程识别词与脚本工具弹窗文案：清理冗长 `VAlert`、竞品插件对照尾注与双行开关解说，修复站点自动签到弹窗底部按钮溢屏问题，统一主操作按钮命名。
  - 精简 STRM 维护与回收站、数据迁移中心（消除文件选择器长标签截断）、系统设定各分页与 6 个核心编辑弹窗中的同义反复副标题与重复 `hint`，仅保留高危边界与关键决策说明。

## [v0.7.3] - 2026-12-24

### Security
- **本地文件管理三层沙箱与内核级防穿越加固**（`internal/filemgr/{path_guard,storage_meta,filemgr,filemgr_test}.go`）：
  - 新增严格三层路径访问策略：第一层绝对封禁 `YOMUSE_DATA_DIR`（含 `secret.key`、`auth.key`、`play.key`、`yomuse.db*` 及祖先目录）与 `/proc`/`/sys`/`/dev`；第二层允许已配置的 `Directories` 与 `YOMUSE_FILEMGR_ROOTS`（优先于系统目录黑名单）；第三层默认拦截 `/etc`、`/bin`、`/sbin`、`/usr`、`/lib*`、`/boot`、`/root`、`/run`、`/var`、`/tmp`。
  - 全部 `list`/`mkdir`/`rename`/`delete` 操作在 `EvalSymlinks` 真实路径校验后改由 Go 标准库 `os.OpenRoot` + 互斥锁执行，从内核层阻断符号链接越界与 TOCTOU 竞态。
  - 修复 `GET /api/v1/download/paths` 返回严格 `DownloadDirectory[]` 对象，避免前端文件管理页因结构不匹配回退打开宿主机 `/`。
- **补全非管理员只读 RBAC 白名单与 `API_TOKEN` 恒定时间鉴权**（`internal/auth/{auth,middleware,auth_test}.go`）：
  - 为普通用户补充 `GET /api/v1/recommend/*`、`/api/v1/tmdb/*`、`/api/v1/douban/*`、`/api/v1/bangumi/*`、`/api/v1/system/setting/public/*` 及 `/api/v1/system/global/user` 只读放行，解决普通用户推荐探索页空白问题。
  - 接通 `API_TOKEN` 独立脚本鉴权通道：仅接受 `X-API-KEY` 与 `Authorization: Bearer` 请求头、强制最小长度 16 且使用 `subtle.ConstantTimeCompare` 恒定时间比对，显式拒绝 `?token=` URL 查询串。

### Fixed
- **统一 35 项内置过滤规则与未知规则 fail-closed 拦截**（`internal/mpcore/{builtin_rules,rules_test}.go`、`internal/indexer/{indexer,rules_eval_test}.go`、`internal/system/{test_tools,rules_groups,rules_custom,system,rules_backups_test}.go`、`internal/subscribe/{subscribe,rss_match}.go`、`web/src/components/cards/{FilterRuleCard,FilterRuleGroupCard}.vue`）：
  - 建立前后端契约一致的 `BuiltinRuleSpecs`（完整覆盖 35 项 MP3 v3 内置规则并兼容 `2160P`/`DV`/`CHINESE`/`FULLSEASON` 别名），`indexer` 与 `rule_test` 统一共用，并补充契约单测防止新增规则漂移。
  - 实现 `ValidateRuleExpression` 校验内置规则与 `CustomFilterRules` 合法性及布尔表达式语法：彻底杜绝 `!UNKNOWN` 等未定义规则被取反静默放行的隐患；新建/编辑规则组及 `rule_test` 直接返回 400，搜索命中异常规则组时 fail-closed 返回 0 条并写明告警日志，启动自动巡检历史规则组并在前端卡片标出无效规则。
- **补齐内置制作组基线词典并打通订阅调度、本地查重与 CookieCloud 同步**（`internal/mpcore/release_groups.go`、`internal/subscribe/{schedule,subscribe,contract_regression_test}.go`、`internal/site/{cookiecloud,site_test}.go`、`cmd/yomuse/main.go`）：
  - 内置对齐 MP3 v3 `ReleaseGroupsMatcher` 的默认制作组词典（覆盖 `NTb`、`CMCTV`、`WiKi`、`FRDS`、`FLUX`、`ADWeb`、`HHWEB` 及常见字幕组），自动与用户自定义 `CustomReleaseGroups` 合并预热至 WASM 池。
  - 真实接通 `SUBSCRIBE_MODE`、`SUBSCRIBE_RSS_INTERVAL`、`SUBSCRIBE_SEARCH`、`SUBSCRIBE_SEARCH_INTERVAL`、`LOCAL_EXISTS_SEARCH`（60 秒缓存 + 词边界精确查重）与 `COOKIECLOUD_AUTH_HEADER` / `COOKIECLOUD_BLACKLIST` / `COOKIECLOUD_INTERVAL`，保存设置即自动重调度任务。
- **修复签到连签解析、剧集总集数自动回填、假动作接口与推荐兜底**（`internal/site/{signin_adapters,signin_test}.go`、`internal/subscribe/subscribe.go`、`internal/dashboard/dashboard.go`、`internal/system/{diagnostics,manage,notification,compat_test}.go`、`internal/transfer/llm.go`、`internal/discover/{discover,discover_test}.go`、`internal/filemgr/storage_meta.go`）：
  - 签到解析先剥离 HTML 标签再提取连续天数与魔力值，修复纯文本响应匹配失败问题。
  - 新建标准电视剧季订阅在未手填总集数且无自定义剧集组时自动并发回填 TMDB `total_episode`/`lack_episode`。
  - 打通 `POST /api/v1/torrent/cache/refresh`（触发真实 RSS 抓取入缓存）、`POST /api/v1/llm/manage` `disconnect`（清空 `LLM_API_KEY`）及 `LLM_PROVIDER` 默认地址回退；`GET /api/v1/dashboard/schedule/{id}/progress` 真实读取调度运行态、版本号兜底由 `v0.2.3` 改为 `dev`；通知渠道引用数改为真实统计绑定用户与启用路由；关闭的音乐推荐不再静默回退豆瓣电影。
  - `GET /api/v1/storage/catalog` 收口对齐真实驱动（`local`/`115`/`quark`/`139`/`ali`），移除未实现的 `123` 与 `openlist`。

### Removed
- **退役前端死 fetch 调用与空壳设置开关，升级 API 契约门禁扫描原生 `fetch()`**（`web/scripts/check-api-contract.mjs`、`web/src/stores/auth.ts`、`web/src/App.vue`、`web/src/views/setting/{AccountSettingSystem,AccountSettingSearch,AccountSettingSite}.vue`）：
  - 新增 `GET /api/v1/login/initialization` 真实接口；彻底移除未接入后端的 `web/src/utils/browserPush.ts`、`web/src/native/notifications.ts` 及其测试文件，升级 `check:api` 门禁同步拦截原生 `fetch()` 死调用（314 路由 / 371 处前端调用 100% 匹配）。
  - 清理后端移除的 `ANIME_GENREIDS` 与前端无对应后端实现的冗余设置项（`APP_DOMAIN`、`WALLPAPER*`、`SCRAP_FOLLOW_TMDB`、`GITHUB_PROXY`、`PIP_PROXY`、`DOH_ENABLE*`、`DOWNLOAD_SUBTITLE`、`COOKIECLOUD_ENABLE_LOCAL`）。

## [v0.7.2] - 2026-12-23

### Fixed
- **订阅编辑保存、15+ 扩展字段完整持久化与电影季号契约修复**（`internal/store/store.go`、`internal/subscribe/{types,subscribe,rss_match,lack_sync,actions,contract_regression_test}.go`、`internal/downloader/qb.go`、`web/src/components/cards/SubscribeCard.vue`）：
  - 新增 `schema_migrations` v4 迁移为既有数据库无损添加 `subscriptions.extra_json` 列；`Subscription` 反序列化全面兼容前端布尔/数字/空字符串混合开关（`best_version`、`best_version_full`、`search_imdbid` 等），并将参数解码错误与“订阅标题不能为空”分流报错。
  - 完整持久化并接入 `keyword`、`include`/`exclude`、`quality`/`resolution`/`effect`、`sites`、`downloader`、`search_imdbid`、`custom_words`、`media_category`、`filter_groups`、`episode_group`、`start_episode`、`manual_total_episode`、`best_version_full` 与 `search_interval`；重置订阅与缺集对账统一按 `start_episode` 计算目标集数；推种支持按订阅指定下载器分派。
  - 电影订阅序列化 `"season": null`（不再输出 `0`），前端卡片同步增加 `type !== '电影'` 守卫，彻底消除电影被标为「S00 / 特别篇」的问题。
- **规则组键名全线对齐、手动搜索接入规则与核心设置真实生效**（`internal/subscribe/rss_match.go`、`internal/system/{rules_groups,compat}.go`、`internal/indexer/{indexer,http,stream}.go`、`internal/notify/notify.go`、`internal/transfer/{autotransfer,nfo,transfer,helpers_http}.go`）：
  - 统一订阅/洗版/搜索规则组键名为前端标准 `SubscribeFilterRuleGroups` / `BestVersionFilterRuleGroups` / `SearchFilterRuleGroups`（兼容读取旧键并同步修复删组级联清理）；手动搜索（含 SSE 流式）接入 `ApplySearchRules`（含 `TorrentsPriority` 排序，已配置规则组且 WASM 不可用时 fail-closed）。
  - 修正 `/api/v1/system/setting/public/{key}` 白名单与读取逻辑（放行 `DefaultMovieSubscribeConfig`/`DefaultTvSubscribeConfig`/`EpisodeFormatRuleTable`/`UserCustomCSS`，真实读取 `IndexerSites`，对公开 `Storages` 脱敏过滤密钥）；打通 `RssSites`、`TransferExcludeWords`、`NotificationSwitchs`、`NotificationSendTime`、`ScrapingSwitchs` 及 `SubscribeSearchStrategy`（`single_page`/`smart`/`full`）。
- **追剧日历契约修复与 TMDB 分集日程并发拉取**（`internal/subscribe/{media_handlers,guards}.go`、`internal/discover/tmdb_query.go`、`cmd/yomuse/script_deps.go`）：
  - 重构 `GET /api/v1/subscribe/calendar` 返回严格 `SubscribeCalendarPage`（`items[].{subscribe, date, episodes, runtime}` 与 `total`），采用 6 并发 + 12 秒总预算拉取 TMDB 真实分集播出日，无 TMDB 时返回合法空数组 `episodes: []` 杜绝前端 `TypeError`。
- **订阅刷新防重入、反代登录限流、样本识别、qB 分类 409、分类策略校验回滚、存储挂载过滤与全量离线图标**：
  - `POST /api/v1/subscribe/refresh` 改为非重入异步单飞（支持 `?sync=true`），消除并发刷新重复拉取与重复推种竞态。
  - 登录限流支持 `YOMUSE_TRUSTED_PROXIES`（默认仅信回环代理）解析真实客户端 IP，改用 `(IP, user)` 组合桶 + 单账号桶 + 高阈值纯 IP 撞库桶，避免反代场景下一人输错锁死全员。
  - 样本文件判断改用词边界正则并叠加 250 MiB 正片体积保护阈值，避免误杀 `-SAMPLEX` 等制作组资源。
  - qBittorrent `setCategory`（单任务修改与批量设分类）遇 `409 Conflict` 自动调用 `createCategory` 后重试。
  - 分类策略 `PUT` 前强制执行 `validatePolicyStruct` 拒绝无效配置，并在首次发布时留存第 1 版基线快照以支持 `rollback/1`。
  - Linux 存储挂载扫描过滤只读（`ro`）、回环设备、`erofs`/`vfat`/泛 `fuse.*`、`/snap`/`/efi` 及 `<256 MiB` 非配置小卷；仪表盘订阅进度卡片忽略路由切换取消异常且未加载时不显示误导性 `0 / 0`。
  - 前端 Iconify 全面切换 `@iconify/vue/offline` 并随 Vuetify 同步加载离线全量包，打包脚本扩展扫描 Vuetify 内置别名与 Go 后端动态图标，生产产物零 `api.iconify.design` 外联请求。

## [v0.7.1] - 2026-12-22

### Added
- **自定义过滤规则、规则组与识别词完整闭环**（`internal/system/{rules_custom,rules_groups,rules_backups_test}.go`、`internal/mpcore/rules.go`、`internal/indexer/{indexer,rules_eval_test}.go`）：
  - 实现 `GET/POST/PUT/DELETE /api/v1/rule/custom*` 与 `/api/v1/rule/groups*` 全套 CRUD、乐观锁 CAS 重排序、规则组删除/重命名级联同步与引用保护，统一返回前端契约包装（`{count, rules}` / `{count, rule_groups}`）。
  - 实现 `POST /api/v1/system/identifiers`（支持乐观锁校验与保存后热重载 WASM 池）并修复 `GET` 返回 `{count, identifiers}` 包装；`indexer` 过滤引擎同步兼容 MP3 数组格式 `CustomFilterRules` 并展开 `FilterRuleGroups` 规则组引用。
- **存储实例、备份、分类策略、整理辅助、下载设置与 TMDB 人物接口补齐**：
  - `POST /api/v1/storage/instances` 保存存储实例列表并无损保留既有密钥 `config`；`GET /api/v1/system/runscheduler` 与 `POST` 共同支持手动触发调度任务。
  - SQLite 数据库备份创建（`VACUUM INTO`）、`PRAGMA quick_check` 完整性校验与安全删除（`internal/system/backups.go`）。
  - 分类策略校验、预览、影响评估与版本回滚（`internal/system/{classification,classification_validate,classification_eval}.go`），完整支持前端嵌套 `target.category_id`、`media_types`、`sources` 与 19 种条件操作符，以及发布/回滚共锁 CAS 409 冲突检测。
  - 整理队列真取消（全流程透传 `taskCtx` 防取消后误记成功）、历史全删保留失败记录、失败恢复动作、对齐 `TransferManualReviewTask` 结构的人工复核队列与提交/丢弃、命名预览、目标路径/集数格式推荐、本地媒体刮削（`internal/transfer/{queue_review,helpers_http,transfer}.go`、`internal/system/sse_hub.go`）。
  - `PATCH /api/v1/download/{hash}` 单任务高级设置（按 `downloader` / Hash 归属精确分派至 qBittorrent 或 Transmission，兼容 `trackers` 数组）、`GET /api/v1/tmdb/person/{id}` 与 `credits/{id}`、Emby/Jellyfin 播放直链、下载历史删除、媒体服务器账号解绑、通知渠道凭据更新、种子缓存重识别，以及 `POST /api/v1/site/reset` 与 `internal/subscribe/actions.go` 全套订阅操作路由。
- **前后端 API 契约自动化 CI 门禁**（`web/scripts/check-api-contract.mjs`、`web/package.json`、`.github/workflows/ci.yml`）：
  - 基于 TypeScript Compiler API AST 提取所有可达前端 `api.*` 调用，与 Go `http.ServeMux` 路由表逐项比对并禁止无 `{$}` 封口的尾斜杠子树通配路由，接入 `npm run check:api` 与 GitHub Actions CI。

### Fixed
- **Go 1.22 `http.ServeMux` 尾斜杠子树吞路与路由冲突**：为 `user/`、`download/`、`site/`、`subscribe/` 集合路由加注 `{$}` 精确匹配封口；修复 `GET /api/v1/tmdb/{id}/{season}` 误匹配非数字路径（如 `person`）的路由覆盖问题。
- **通知、搜索、订阅与历史边界回归**：修复前端裁剪后的空引用并补齐 Go 并发 `-race` 与跨下载器分派单测。

### Removed
- **前端超边界入口裁剪与 42 个死文件退役**：移除在线更新、重启、Passkey/OTP、MCP 密钥、GitHub 设备授权、站点自动登录、字幕搜索、AI 推荐/重整、豆瓣影评、非 TMDB 人物切换、订阅分享/关注/所有权、音乐识别缓存与成员授权/ClawBot 扫码管理等无对应后端的空入口及 42 个不可达组件/单测文件。
- **退役后端死路由**：移除 `github/auth/*`、`POST /api/v1/notification/manage`（501 桩）、`POST /api/v1/mfa/passkey/authenticate/start`、`GET /api/v1/site/auth`、`subscribe/follow`。

## [v0.7.0] - 2026-12-22

### Added
- **统一打分消歧的 TMDB + LLM 识别引擎与 MP3 v3 1:1 媒体接口**（`internal/discover/{recognize,recognize_test,mp3_media,mp3_media_test,discover,public_feeds}.go`）：
  - 废除盲取 TMDB 第 1 条结果的写法，新增综合打分消歧（中/原名精确匹配、前缀/包含、年份误差容忍、媒体类型与评分），拉取完整 TMDB 详情（`genre_ids`/`genres`/`origin_country`/`original_language`/`studios`/`runtime`/`credits`/`external_ids`），内置 30 分钟 TTL 缓存，并在 TMDB 未命中时自动触发 LLM 兜底回查；手动识别与自动整理共用同一引擎。
  - 严格对照 `MoviePilot v3` 源码 1:1 翻译 `GET /api/v1/media/groups/{id}`（TMDB 剧集组）、`GET /api/v1/media/group/seasons/{id}`（按 `order` 归并重编号）、`GET /api/v1/media/seasons`（支持 ID 或标题+年份查季）、`GET/POST /api/v1/media/mapping*`（跨源豆瓣/Bangumi→TMDB 持久化映射，并发加锁并对齐 `tmdb_type`/`tmdb_season`）与 `GET /api/v1/bangumi/credits/{id}`。
  - 哔哩哔哩探索发现接入真实公开 PGC 索引接口（15 分钟缓存，失败回退）。
- **自动整理、真实 `category.yaml`、MP3 `TmdbScraper` 全套刮削与 `fsnotify` 实时目录监控**（`internal/transfer/{transfer,autotransfer,category,category_and_policy_test,nfo,watcher,http}.go`）：
  - `matchCategoryYAML` 彻底重构为严格元数据语义：`genre_ids` 仅按 TMDB 整数集合比对、`origin_country`/`original_language` 仅按 ISO 码精确匹配、支持 `release_year` 区间与未知键 fail-closed，彻底解决 `2160p` 文件名被误判进动漫（`genre_ids: '16'`）的问题。
  - 新增覆盖策略 `TRANSFER_OVERWRITE_MODE`（默认 `size` 仅更大文件才覆盖，另支持 `never`/`always`/`latest`），扩展命名模板至 13 个占位符，整理历史同步落库真实 `tmdb_id`/`image`/`file_size`/`category`。
  - 1:1 翻译 MP3 `TmdbScraper`：写入电影/整剧/季（`season.nfo`）/单集（使用单集自身 TMDB ID 防 Emby 覆盖）完整 NFO 与全套艺术图（`poster.jpg`、`backdrop.jpg`、`seasonXX-poster.jpg`、`<video>-thumb.jpg`）。
  - 接入 `github.com/fsnotify/fsnotify` 实时目录监控（5 秒防抖 + 2 秒文件大小与修改时间稳定性校验，修改 `Directories` 自动热重载），并为 `GET /api/v1/transfer/queue/page` 接入真实在途队列分组契约。
- **追剧订阅闭环与 Transmission 核心主链路全面接管**（`internal/subscribe/{lack_sync,rss_match,subscribe,guards,closed_loop_test}.go`、`internal/downloader/{tr_core,tr_core_test,qb,http}.go`）：
  - 新增整理入库后单调扣减 `lack_episode` 及巡检前全量对账，打通追剧保护 v2 的 `lack_episode == 0` 完结观察与自动升全季洗版闭环。
  - 修复 `filterAndSortCandidates` 过滤规则与 `TorrentsPriority` 互斥的缺陷，支持剧集一轮推送多集非重叠分集（拦截部分重叠分集包）、主动搜索追加英文原名与 IMDb ID 联合检索去重，并收紧 RSS 匹配避免短剧名误命中。
  - Transmission 正式接入默认推种、多下载器全量合并列表（含多 qBittorrent 实例）、自动整理扫描与按 Hash 归属精确启停删控制。
- **STRM NFO 同步、实时 SSE 消息流与真实数据接口替换空壳**（`pkg/strm/{path,scanner,strm_test}.go`、`internal/cloudstrm/generate.go`、`internal/system/{sse_hub,sse_hub_test,compat,system}.go`、`internal/filemgr/filemgr.go`、`internal/indexer/{indexer,http}.go`、`internal/notify/notify.go`）：
  - 打通 `strm_rules.sync_nfo`，支持全量/增量同步同名 `.nfo` 及目录级 `tvshow.nfo`/`movie.nfo`/`season.nfo`（试运行模式严格禁写）。
  - `GET /api/v1/system/message` 升级为管理员范围实时 SSE 推送中心；将 `history/download`、`transfer/tasks/manual-reviews`（对齐前端 `{items, total}` 分页）、`system/database/backups`、`system/usage/statistic`、`storage/catalog`、`search/last/context`、`media/classification/history`（完整策略快照）全部接入真实数据。
  - 彻底删除后端已退役的防 404 空壳路由（`plugin/agent_pets`、`github/community`、`mfa/passkey/list`、`message/webpush/public-key`、`anilist/*`）及前端 `App.vue` 的死 WebPush 调用。

### Fixed
- **WASM 并发池热更新缺陷**（`internal/mpcore/{pool,pool_test}.go`）：修复 worker 超时替换后未更新 `p.workers` 切片的问题，串行化 `WarmupOptions` 并在全部实例预热成功后再发布 `activeOptKey`，遇并发关闭自动重试新实例。
- **JS 沙箱核心密钥与数据库物理保护**（`internal/toolbox/{sandbox_fs,sandbox_fs_test}.go`）：基于 `EvalSymlinks` 递归祖先解析，物理禁止 `ctx.fs.*` 读写、复制、硬链接、重命名或递归删除 `secret.key`/`auth.key`/`play.key`/`yomuse.db*` 及核心数据目录本身，同时保留所有业务媒体/下载目录的放手自由。

## [v0.6.0] - 2026-12-22

### Added
- **工具箱 4 项原生工具全面升级（全面兼容 qBittorrent + Transmission）**：
  - **Emby 联动删除（方案 A 双轨工作台）**（`internal/cloudstrm/{linked_config,service,webhook,http,linked_dual_test}.go`、`internal/downloader/linked_ops.go`、`internal/store/linked_delete.go`、`LinkedDeleteDialog.vue`）：整合本地整理文件联动删种/停种（`LinkedMediaDel` 同源能力，多集部分删仅停种、全删才移种，内置 fail-closed H&R 保护与防误删根边界校验）与云端 STRM 延迟回收站队列（可倒计时内一键撤销）。
  - **远程识别词同步**（`internal/system/{remote_identifiers,remote_identifiers_test,scheduler}.go`、`RemoteIdentifiersDialog.vue`）：支持 TXT / JSON 索引 / Etherpad 多格式远端订阅、动态 Cron 调度、代理与重试、分区无损替换自定义识别词并实时热加载至 Rust WASM 识别池。
  - **站点自动签到**（`internal/site/{signin,signin_config,signin_adapters,signin_test}.go`、`SiteSignInDialog.vue`）：纯轻量 HTTP 签到 + 登录保活双任务矩阵，严格检测 Cookie 失效 / Cloudflare / 验证码拦截，支持随机/Cron/间隔调度、当日防重缓存与 14 天执行历史。
  - **批量替换 Tracker**（`internal/downloader/{tr,tracker_replace,tr_and_tracker_test}.go`、`ToolboxDialogs.vue`）：支持 qBittorrent 与 Transmission（自动兼容 TR 4.x `trackerList` 与 3.x `trackerReplace`）全量 `/torrents/trackers` 扫描、多行批量替换规则与 Passkey 脱敏预览。
- **单文件 `.js` 脚本扩展引擎 v3（三档权限 · 全套本地文件与双下载器桥接 · 声明式工作台 · URL / 社区源安装）**（`internal/downloader/{tr_sandbox_ops,sandbox_remove}.go`、`internal/system/emby.go`、`internal/toolbox/{sandbox,ctx_api,sandbox_bridge_v3,sandbox_fs,script_view,script_install,http_v3,templates_v3,tampermonkey_v3_test}.go`、`cmd/yomuse/{script_deps,routes_test}.go`、`ScriptInstallDialog.vue`、`ScriptViewDialog.vue`、`ScriptTriggersTab.vue`、`useToolboxTampermonkey.ts`、`docs/SCRIPT_TOOLS.md`）：
  - **三档透明权限体系**：常规（`qb.write`、`tr.write`、`subscribes.write`、`sites.write`、`emby.write`、`fs.read`、`http.extended`）、扩展写（`downloader.add`、`fs.write`）与高危（`downloader.delete`、`fs.delete`，卡片与安装/权限升级弹窗标红并要求人工确认），采用知情授权后放手执行模式并保留 Dry-Run 模拟试跑。
  - **核心能力扩展**：新增 Transmission 全套控制、双下载器推种与删种（支持可选 `deleteFiles` / `respectHR` 与 `isHRProtected(hash)`，开启 `respectHR` 时 H&R 规则与多 Tracker 检查均 fail-closed）、完整本地文件与硬链 `ctx.fs.*`（`list`/`stat`/`readText`/`writeText`/`mkdir`/`rename`/`link`/`copy`/`remove`）、`ctx.emby.post`（API Key 留在内核）、`ctx.subscribes.update/delete`、`ctx.sites.list/setEnabled`、`ctx.download.listClients()`。
  - **声明式零 XSS 工作台与分发更新**：支持导出 `exports.view(ctx)` + `exports.onAction(actionId, payload, ctx)` 原生渲染 KPI / 提示 / 可搜索表格 / 确认按钮（单飞并发锁与停用取消）；支持 `// ==YoMuseScript==` 头部、GitHub `blob → raw` 自动转换、单链接预检安装与 Diff 权限升级告警、`scripts.json` 社区源订阅；新增 4 套实战脚本模板（Emby 播放限速、剧集打标、做种辅种面板、过期种清理）。
- **独立「模板库」Tab 与自定义模板持久化管理**（`internal/toolbox/{templates,templates_store}.go`、`ScriptTemplatesTab.vue`、`ScriptCodeTab.vue`、`ToolboxScriptEditorDialog.vue`、`useToolboxScripts.ts`）：
  - 将 10 套官方内置模板收口为 4 大业务分组（下载与做种 / 媒体与追剧 / 网盘与通知 / 声明式面板）并独立为编辑器首 Tab，彻底释放「代码与接口」全高编辑空间；支持新建/编辑/删除自定义模板、代码页一键「存为模板」、隐藏不需要的内置模板与一键恢复、一键复制 AI 写脚本规范提示词，以及全面更新的 `接口速查 (ctx.*)`。

## [v0.5.0] - 2026-12-22

### Added
- **原生「追剧保护助手 v2」全生命周期守护引擎与 4 标签工作台**（`internal/subscribe/{guard_config,guards,guard_lifecycle,guard_stalled,guard_http,guard_v2_test}.go`、`internal/downloader/qb_ops.go`、`internal/discover/tmdb_query.go`、`web/src/views/toolbox/{SubscribeGuardDialog,GuardOverviewTab,GuardLifecycleTab,GuardStalledTab,GuardWashTab}.vue`、`useToolboxGuard.ts`、`guardTypes.ts`）：
  - **暂停与完结守卫**：新增未上映/未开播自动暂停与临近开播窗口自动唤醒、周更/冬歇长间隔自动暂停、在途下载挂起「下载待定（`P`）」防重复推种、普通剧集集齐后「完结前观察守卫」（严格校验 TMDB 季集有效数据防误完结），以及完结快照 TMDB 加更自动复活订阅并通知。
  - **死种与防重下**：新增周期进度增量停滞判定、Tracker 响应错误关键字（如 `unregistered` / `not exist` / `banned`）死种检测、受持久化 H&R 记录 / 站方 H&R 规则 / 排除标签三层防护的安全自动删种（自动删种与删源文件默认关闭）、手动删种连续缺失去抖，以及坏种指纹黑名单（已接入 `SearchOne` 与 `RSS` 匹配自动跳过，防止反复拉回同一死种）。
  - **自动洗版全生命周期**：支持普通订阅完结自动创建洗版订阅、分集洗版集齐自动提升为全季洗版，以及电影 / 全季 / 分集独立洗版时限自动收口。
  - **工作台交互**：升级为与「QB 任务管家」同源的 `1060px` 居中 4 标签工作台（`守护总览` / `暂停与完结守卫` / `死种与防重下` / `自动洗版`），支持只读「模拟演练（Dry-Run）」和受控订阅/黑名单单条快捷干预；同步退役 `ToolboxDialogs.vue` 中旧版 3 字段小弹窗分支。
- **JS 沙箱引擎 v2（事件钩子 + 独立鉴权 Webhook + 显式权限写 API + 模拟试跑器）**（`internal/toolbox/{events,sandbox,sandbox_bridge,sandbox_bridge_v2,ctx_api,text_util,registry_defaults,templates,http,sandbox_v2_test}.go`、`internal/auth/{auth,middleware}.go`、`internal/store/secrets.go`、`internal/system/system.go`、`internal/transfer/transfer.go`、`internal/cloudstrm/{service,webhook}.go`、`cmd/yomuse/script_deps.go`、`web/src/views/toolbox/{ToolboxScriptEditorDialog,ScriptCodeTab,ScriptTriggersTab,ScriptSimulatorTab,ToolboxScriptCards}.vue`、`docs/SCRIPT_TOOLS.md`）：
  - 新增内核事件订阅 `exports.onEvent(ev, ctx)`（`download.added` / `transfer.done` / `subscribe.completed` / `emby.webhook`）与独立鉴权回调入口 `exports.onWebhook(req, ctx)`（自动签发 AES-256-GCM 静态加密 `ym_sk_*` 密钥、常量时间校验、支持在线重置与删脚本自动清除）。
  - 新增显式最小权限机制 `exports.meta.permissions`：`qb.write`（分类/标签/停启/限速，永久不含删种）、`subscribes.write`（建订阅/改状态）、`http.extended`（单次 HTTP 配额由 30 放宽至 200）；单脚本隔离 KV 上限提升至 `1 MB`；新增只读 `ctx.sites.getTraffic()`、`ctx.transfer.listHistory()`、`ctx.tmdb.search/get`、`ctx.emby.refresh()` 及纯 Go 零依赖中文工具 `ctx.text.pinyin / t2s / s2t`；扩展至 6 套官方模板（新增种子自动分类打标、Plex/Emby 中文拼音排序、快捷指令 & Webhook 自动订阅）。
  - **安全与并发加固**：沙箱 HTTP 客户端禁用环境变量代理防止绕过 DNS 固定解析与元数据 SSRF 防护；Dry-Run 模拟试跑全方法（含 `GET`/`HEAD`）拦截外部请求；结果条目数上限 `200`、字段长度与 Webhook 响应体（`256 KB`）严格截断防内存放大；修复 `DispatchEvent` / `runDueScripts` 与 `Shutdown()` 的 `WaitGroup` 并发入场竞态。

## [v0.4.0] - 2026-12-21

### Added
- **纯 Go `goja` 单文件 `.js` 沙箱扩展工具引擎与 `/data/tools/*.js` 热加载**（`internal/toolbox/{sandbox,sandbox_bridge,ctx_api,scripts,scripts_run,templates,http}.go`、`internal/store/{secrets,store}.go`、`internal/system/emby.go`）：
  - 零 Python / Node 依赖、零 CGO；用户可直接在网页点击 **「+ 新增脚本工具」**（内置 3 个官方可即用模板：**OpenList 目录定时刷新**、**自定义 Webhook 推送**、**媒体库与追剧巡检简报**，支持上传本地 `.js` 文件、在线试跑、编辑与二次确认删除），或直接将单个 `.js` 文件放入数据目录 `/data/tools/` 实时热加载。
  - 开放受控白名单 `ctx.*` 能力（`ctx.config` / `ctx.env` / `ctx.http` / `ctx.notify` / `ctx.qb.listTorrents()` / `ctx.subscribes.list()` / `ctx.emby.stats()/get(path)` / 单脚本隔离 64KB `ctx.kv` / `ctx.log`）与 5 位标准 Cron 后台定时调度，完整联动「管理工具箱」的后台启停与卡片隐藏。
  - **沙箱与凭据安全加固**：全链路 `runSandboxed` 拦截死循环与异常 getter、`regexp2.DefaultMatchTimeout=2s` 防止正则回溯挂起、DNS 固定解析拦截云元数据与带 Zone IPv6 链路本地 SSRF、`ToolScriptConfig:*` 自动 AES-256-GCM 静态加密且禁止通用 setting 接口读取/覆盖、仅加载普通小写 `.js` 文件（防符号链接/FIFO/超大分配）、唯一临时文件原子落盘与严格 `fileMu → prefMu → mu` 锁序和优雅停机等待。
- **声明式 Schema 自动配置弹窗与《脚本工具开发指南》**（`ToolboxSchemaDialog.vue`、`ToolboxScriptEditorDialog.vue`、`ToolboxBuiltinCards.vue`、`useToolboxScripts.ts`、`useToolboxRegistry.ts`、`pages/toolbox.vue`、`docs/SCRIPT_TOOLS.md`）：
  - 根据脚本导出的 `exports.schema` 自动渲染居中配置表单（支持文本、加密密码留空保底、数字、开关、下拉与多行文本），执行回执统一复用双列居中 `ToolboxResultDialog` 并按 `script:<id>` 命名空间隔离结果键。
  - 新增 AI 友好的 [SCRIPT_TOOLS.md](./docs/SCRIPT_TOOLS.md) 规范文档，方便用户或社区直接生成并分享兼容单文件脚本工具。

## [v0.3.0] - 2026-12-21

### Added
- **全局网盘与 STRM 302 模块总开关（`ENABLE_STRM` / `YOMUSE_ENABLE_STRM`）**（`internal/system/system.go`、`internal/cloudstrm/{service,http,webhook,generate,logs}.go`、`web/src/utils/strmFeature.ts`、`AccountSettingSystem.vue`、`DefaultLayout.vue`、`useDashboardLayout.ts`、`pages/strm.vue`）：
  - 支持通过 Docker 环境变量 `YOMUSE_ENABLE_STRM=false` 开箱关闭，或在「设定 → 系统 → 功能模块」界面一键热切换并持久化。
  - 关闭后实时隐藏侧边栏/移动端底栏 `STRM 管理`（分组自动收口为 `下载与整理`）、停止网盘状态轮询、仪表盘首行自动收口为 2 列并隐藏网盘卡与 4 列 302 KPI、直访 `/strm` 显示禁用引导页；后端同步阻断 `/play/{id}` 与 STRM 维护/写入接口、主动取消运行中的生成任务并暂停云端回收站，同时通过独立 SQL 队列查询保障纯本地 Emby 联动删除无饥饿持续可用。
- **统一工具箱注册表与「管理工具箱」双开关 / 场景预设**（`internal/toolbox/{registry,http}.go`、`internal/system/scheduler.go`、`ToolboxManagerDialog.vue`、`ToolboxToolCard.vue`、`pages/toolbox.vue`、`useToolboxState.ts`）：
  - 新增 `/api/v1/toolbox/{registry,preferences,preset}` 管理员接口与可扩展注册表契约（预留 `origin`、`config_mode`、`schema` 字段为后续单文件脚本扩展铺路），并发更新通过互斥锁防丢写。
  - 工具箱新增「管理工具箱」居中弹窗：提供 **全功能（PT + 网盘）/ 纯本地 PT 玩家 / 极简追剧模式** 3 套场景预设（严格遵守安全不变量，永不自动开启 `ToolQBAutoClean.enabled`）以及每项工具独立的「后台启用 / 显示卡片」双开关；停用工具将即时取消运行中的调度任务、暂停后续巡检与 Emby 删片 Webhook，卡片展示虚线停用态与一键「重新启用」。

## [v0.2.9] - 2026-12-21

### Changed & Improved
- **仪表盘「存储空间」切换为经典极简细环**（`web/src/views/dashboard/AnalyticsStorage.vue`）：移除 28 格齿轮感外圈刻度，改用 `6px` 极简圆环 + `1px` 内嵌发丝细圈，保留原版朴素多卷小标签与点击单卷聚焦联动，并对环内长卷名副标签增加按中英文宽度的防重叠截断保护。

## [v0.2.8] - 2026-12-21

### Added
- **原生「QB 任务管家」（对齐 `qbautoclean` v1.4.3 全能力）与三页签居中工作台**（`internal/downloader/qb_*.go`、`internal/site/butler_provider.go`、`web/src/views/toolbox/ToolboxButlerDialog.vue`、`ButlerOverviewTab.vue`、`ButlerHrRulesTab.vue`、`ButlerSitePicker.vue`、`ButlerCleanupTab.vue`）：
  - 实现三路 H&R 识别与 fail-closed 评估引擎（多行规则解析、安全缓冲、分享率保底做种时长、未知站点策略、豁免域名、不安全状态跳过、缺失 `tags`/`seeding_time` 保护与配置重叠告警）。
  - 基于 `golang.org/x/net/html` 实现同站重定向校验与 `#outer` DOM 隔离解析（排除导航与 NFO）：支持推种异步详情页 H3/H5/`H&R: 3day` 核验（带严格标题与唯一候选匹配保护）以及删前 `myhr.php?hrtype=1/2`、`hnr.php` 与内存态 `hnr.php?id=<digits>` 二次核验（30 分钟凭据指纹缓存）。
  - 支持存量站点补标、双读加锁孤儿空标签回收、watchlist 与最近 50 条清理历史持久化，以及 `/api/v1/download/butler/{status,dry-run,run,refresh-site-cache}` 管理员工作台 API。
- **仪表盘 6 行极简布局与「网盘与 302 KPI」四列实时板块**（`web/src/pages/dashboard.vue`、`dashboardGridConfig.ts`、`useDashboardLayout.ts`、`useDashboardCloudOverview.ts`、`CloudStrmKpiCard.vue`）：
  - 新增单源引用计数共享轮询与 4 列真实数据 KPI 卡（`STRM 资产记录` / `播放与 302 活动` / `302 URL 缓存` / `通道与联动删除`，严格零横条），支持与顶部多网盘芯片联动及完整纳入排序/开关体系。
  - 配置存储升级至 V2，默认收敛为「上 3 行影音（核心资产 / 推荐与追剧 / 最近添加）+ 下 3 行运维（网盘与 302 KPI / 下载与任务 / 宿主机监控）」，`我的媒体库` 与 `快捷操作` 默认关闭保留自定义开关。

### Changed & Improved
- **合并退役「下载自动标签」并精简工具箱至 3×2（6 卡）**（`web/src/pages/toolbox.vue`、`ToolboxDialogs.vue`、`useToolboxState.ts`、`qb_butler_store.go`）：推种主标签、来源站点标签、媒体分类与 qB 分类全部收口进 QB 任务管家第 3 页签，彻底移除旧 `ToolboxCleanDialog.vue` 与重复入口（保留旧库键 `ToolDownloadSiteTag` 只读迁移桥接）。
- **核心仪表盘卡片视觉精修**（`AnalyticsStorage.vue`、`AnalyticsMediaStatistic.vue`、`CloudStrmCard.vue`、`DashboardSubscribeProgress.vue`、`AnalyticsSpeed.vue`、`AnalyticsScheduler.vue`、`DashboardQuickActions.vue`）：本地存储新增 28 格精密刻度外环并支持点击原版多卷芯片聚焦单卷；媒体统计移除挤占宽度的 40px 圆形头像彻底消除月增截断；网盘空间升级为多盘切换芯片消除双盒嵌套与溢出隐藏；追剧进度与后台服务改为 1px 发丝线列表；实时速率新增滚动微折线；快捷操作收敛为单行水平胶囊条。

## [v0.2.7] - 2026-12-20

### Security
- **鉴权边界、登出吊销与防爆破全面加固**（`internal/auth/auth.go`、`middleware.go`、`ratelimit.go`、`web/src/stores/auth.ts`）：收紧非管理员路由白名单（禁止普通用户修改全局分类策略或触发全站 RSS 匹配）；收窄 URL `?token=` 鉴权仅限 SSE 与日志下载端点；新增 `revoked_tokens` 服务端 JTI 吊销（前端登出自动携带 `Authorization: Bearer` 触发吊销）与按 IP/用户名双维度滑动窗口登录失败限流（返回 HTTP 429 与 `Retry-After`）。
- **多用户订阅读写归属隔离与 fail-closed 防护**（`internal/subscribe/subscribe.go`、`media_handlers.go`、`media_handlers_test.go`）：`subscriptions` 补齐 `username` 归属列，普通用户仅可查看、搜索、修改与删除本人订阅（列表、追剧日历、详情与按媒体反查同步隔离，超管保有全局管理权限），并区分 `sql.ErrNoRows` 与数据库异常，彻底消除存储报错时 fail-open 绕过。
- **敏感配置 AES-256-GCM 静态加密与旧库自动升级**（`internal/store/secrets.go`、`store.go`、`internal/migrate/mp3.go`、`internal/system/compat.go`）：对站点 Cookie、下载器/媒体服务器/通知渠道配置、各类密码与 API Key（含 `MediaServerAccountBindings`）落地 `enc:v1:` 静态加密；引入 `schema_migrations` 版本化迁移（v1–v3），旧库升级时自动在事务内回填加密存量明文敏感行并保留向后兼容读取；MP3 迁移导入改经 `SetSettingTx` 加密落盘。

### Changed & Improved
- **前端 214 个历史废弃文件彻底退役与体积瘦身 37%**（`web/src/main.ts`、`web/package.json`、`web/vite.config.ts`）：卸载模块联邦、引导等 4 个废弃重依赖，移除已由原生工具箱替代的 MP3 插件市场/联邦运行时/社区徽章/宠物组件及冗余字重（HarmonyOS 字体按需收口为 4 字重）；`web/dist` 从 51.88 MB（1,045 文件）降至 **32.57 MB（723 文件）**，PWA 预缓存由 473 条降至 397 条；修正 PWA 死快捷方式 `./apps` → `./strm` 与遗留 `YoMovie` 临时文件/响应头命名。
- **仪表盘 5 张核心卡片错误态统一与 STRM 规则表窄屏优化**（`DashboardCardError.vue`、`AnalyticsStorage.vue`、`AnalyticsMediaStatistic.vue`、`DashboardSubscribeProgress.vue`、`AnalyticsScheduler.vue`、`AnalyticsWeeklyOverview.vue`、`StrmRulesTab.vue`、`strm.vue`）：消除 5 张核心仪表盘卡静默吞错，统一提供首屏失败重试与刷新失败保留快照预警胶囊；STRM 规则行保留高频「定向目录 / 增量」直出，将「编辑规则 / 全量扫描（高耗时）/ 删除规则」收口至 `⋯` 菜单并接入二次确认弹窗，消除窄屏横向拥挤。
- **全仓大文件模块化拆分、SQL 收口与测试/CI 补强**（`internal/store/queries.go`、`rust/mp-core-wasm/src/lib.rs`、`.github/workflows/ci.yml`、`AGENTS.md`）：拆分全仓全部 9 个超 550 行非测试 Go 文件及 `dashboard.vue` / `strm.vue` 实现全仓 0 超限；首批 19 处跨包裸 SQL 收口至强类型 `Store` 方法；补齐 Rust 解析核 38 项纯逻辑单测、Go 薄弱包单测（`httpx` 100%、`filemgr` 60%、`cloud` 36.8%、`discover` 25%）、前端 5 套核心单测及 `vue-tsc` 0 报错基线，并将 Rust、Go `-race` 与前端门禁全面接入 CI。

### Fixed
- **媒体服务器账号绑定持久化修复**（`internal/system/compat.go`）：修复 `GET/POST /api/v1/mediaserver/account-bindings` 仅返回假成功未落库的问题，改为加密持久化至 `MediaServerAccountBindings`。

## [v0.2.6] - 2026-12-17

### Added
- **4K 居中对称悬浮双胶囊壳层与动态品牌 Logo**（`VerticalNavLayout.vue`、`VerticalNav.vue`、`DefaultLayout.vue`、`BrandLogo.vue`、`yomuse-tokens.scss`）：桌面端升级为 `1920px` 居中 1:1 对称大舞台（`236px` 悬浮玻璃左栏 + `56px` 顶部 `16px` 圆角悬浮玻璃胶囊），坚持标准 `16px` Apple 暗房字阶比例；L2 模块切换内置顶栏胶囊、L3 页内筛选位于内容区顶部彻底消除空洞；侧栏 `YOMUSE` 标志启用 2.8s 柔和慢波 `Swiss Columns Pulse` 动效（尊重 `prefers-reduced-motion`）。
- **「工具箱」原生扩展中心（`/toolbox`）与 7 项内置自动化控制**（`toolbox.vue`、`useToolboxState.ts`、`ToolboxCleanDialog.vue`、`ToolboxDialogs.vue`、`ToolboxResultDialog.vue`）：在 `系统` 分组新增 `工具箱` 导航，3 列对称卡片集中管理保种安全清理、下载自动标签、批量替换 Tracker、Emby 联动删除（Webhook 一键复制 + 延迟秒数 + 独立密钥）、追剧保护助手、站点自动签到与远程识别词同步；新增通用双列居中执行结果弹窗（状态筛选胶囊 + 搜索 + 单站「忽略签到」持久化）。
- **HR 自动识别打标与双轨定时保种清理**（`internal/downloader/qb.go`、`qb_clean.go`、`qb_test.go`、`internal/subscribe/rss_match.go`、`subscribe.go`、`cmd/yomuse/main.go`）：推种全链路透传 `hit_and_run` 与站点级 HR 规则自动附加 `HR` 标签（兼容 `/api/v1/download/` 与 `/api/v1/download/add`）；保种安全清理支持「非 HR 完成后默认 30 分钟自动清理（校验 `transfer_history` 已入库防误删）+ HR 种子达标后自动释放」双轨引擎、分组试运行预览与每 10 分钟定时任务 `qb_auto_clean`（默认关闭）。
- **STRM 管理 4 视图运行日志中心与 YoLink 历史日志迁移**（`internal/store/activity.go`、`internal/cloudstrm/logs.go`、`pkg/strm/scanner.go`、`pkg/playback/handler.go`、`internal/migrate/yolink.go`、`StrmLogsTab.vue`）：导航统一命名为 `STRM 管理`，提供生成日志（失败项一键重试）、302 播放日志（90 秒连播聚合）、实时扫描终端与任务历史（居中详情弹窗 + 已归档规则可读化），支持从 YoLink 无损只读导入历史生成日志与任务记录。
- **全局 SSE 实时日志流与下载接口**（`internal/system/logging.go`、`logging_test.go`、`internal/system/system.go`、`cmd/yomuse/main.go`）：`GET /api/v1/system/logging` 升级为 `text/event-stream` 长连接推送（历史尾部回放 + 20s 心跳）并兼容 `length=-1` 纯文本预览，补齐 `GET /api/v1/system/logging/download/{filename}`，并将全站 Go 运行日志镜像至实时日志流；`POST /api/v1/system/runscheduler` 支持 `sync: true` 同步回执。

### Fixed
- **全站弹窗开关与语义柔底按钮对比度根治**（`yomuse-tokens.scss`、`_semantic-tonal.scss`、`yomuse-overrides.css`、`StrmDrawer.vue`、`StrmLogsTab.vue`、`strm.vue`）：修复 Teleport 弹窗内 `VSwitch` 隐形及开启态滑块误用暗色 `--ym-primary-ink` 发黑的问题（新增 `--ym-switch-*` 专用 Token，开启滑块纯白 `#ffffff`）；为语义 `tonal` 按钮补齐 `1px solid` 边框并关闭原生 `.v-btn__underlay` 消除暗红发糊，中性取消/关闭按钮显式指定 `color="default"`。
- **仪表盘、侧栏、媒体整理与站点签到细节修复**（`AnalyticsMediaStatistic.vue`、`AnalyticsWeeklyOverview.vue`、`TransferHistoryView.vue`、`VerticalNav.vue`、`zh-CN.ts`、`internal/site/site.go`）：修复「媒体统计」数字折行与截断、移除「入库统计」多余 Emoji、消除侧栏底部横向灰条与搜索框截字、优化「媒体整理」片名列宽/路径降噪/去除重复大标题；站点签到增加单站 12s 超时、将 `HTTP 404` 归类为「无签到页」并支持按站忽略。

## [v0.2.5] - 2026-12-16

### Added
- **完整多用户体系、MP3 账号无损迁入与默认拒绝权限边界**（`internal/store/users.go`、`internal/auth/auth.go`、`internal/auth/users.go`、`internal/migrate/mp3.go`、`internal/migrate/mp3_sqlite.go`）：新增 `users` 表与多用户 `/api/v1/user/*` CRUD，兼容 MoviePilot `bcrypt` 与本地 `scrypt` 密码直登；MP3 迁移支持一并导入用户与 `userconfig`（检测到真实管理员后自动退役默认 `admin`）；Token 绑定不可复用数字 `uid` 与密码哈希版本，建立默认拒绝的超管管理边界、自助资料专用 SQL、最后一名启用超管事务保护与按用户 ID 隔离的配置键校验。
- **PT 站点并发直搜、站点浏览与 WASM 标题解析**（`internal/indexer/nexusphp.go`、`internal/indexer/nexusphp_parser.go`、`internal/indexer/stream.go`、`internal/site/site.go`）：新增通用 NexusPHP（`torrents.php`）与 JSON API 并发搜索及 SSE 流式接口（`/api/v1/search/title/stream`、`/api/v1/search/media/{id}/stream`），接入 WASM `ParseMetaBatch` 输出清晰 `meta_info.name`、Free/2X/50%/HR 优惠标识与 `GET /api/v1/site/resource/{id}` 站点资源浏览；复用按代理隔离的连接池并修复 `GetByID` 兼容数字 ID 恢复站点图标。
- **Telegram / 企业微信真实推送、通知模板与历史通知**（`internal/notify/notify.go`、`internal/system/notification.go`、`internal/system/notification_templates.go`）：直连 Telegram Bot（支持代理）与企业微信应用（支持 `access_token` 缓存与自定义代理），补齐 `/api/v1/notification/channels*`、4 个通知模板的 `context`/`options`/`preview`/`test` 接口，新增 `notifications_log` 持久化最近 200 条通知并接通顶栏小铃铛 `/api/v1/message/notification`；统一映射领域事件（如 `transfer.completed` → `整理入库`）并对所有凭据别名与网络错误 URL 做脱敏处理。
- **快捷诊断工具与 Emby 存在性/分集查询**（`internal/system/diagnostics.go`、`internal/system/emby_exists.go`、`internal/system/manage.go`）：实现网络连通测试（7 目标）、系统模块自检（9 模块真实探针）、种子与识别缓存查询/清理、Emby 严格存在性/合并集展开/多服务器并集与 `season_info` 缺集计算，以及 `/api/v1/llm/manage` 与 `/api/v1/storage/manage` 消除 501 弹窗。
- **离线分片中文字体升级**（`web/src/main.ts`、`web/src/styles/yomuse-tokens.scss`、`web/vite.config.ts`、`DESIGN.md`）：引入本地分片 `Inter + HarmonyOS Sans SC + JetBrains Mono`（PWA 排除中文字体分片按需懒加载），同步优化 `TorrentCard.vue` 标题层级、双行截断与 `--ym-text` 语义 Token。

### Fixed
- **CI 生产构建海报地址 `undefined` 根治**（`web/vite.config.ts`、`web/src/utils/imageUtils.ts`、`web/src/pages/resource.vue`）：固化 `VITE_API_BASE_URL` 默认值为 `/api/v1/` 并补齐运行时兜底与回归单测，彻底修复无 `.env.production` 时海报与站点图标路径异常。
- **LLM 凭据状态保活与防覆盖**（`internal/system/system.go`、`internal/system/manage.go`、`AccountSettingSystem.vue`）：`/api/v1/system/env` 输出 `LLM_API_KEY_CONFIGURED` 并在提交 `null`/空值/脱敏占位时保留既有密钥；`llm/manage` 拒绝将已存密钥转发至未保存的自定义 `base_url`。
- **前端 MP3 空壳入口清理**（`AccountSettingSystem.vue`、`UserProfileView.vue`、`AccountSettingNotification.vue`、`ChannelFeatureSettings.vue`）：裁撤 AI 智能体/桌宠/语音/MCP、GitHub Token 授权卡片、社区勋章、插件/工作流共享、个人中心 OTP/Passkey/空绑定按钮及消息范围「插件/智能体」行，保留精简 4 字段 LLM 识别兜底面板。

## [v0.2.4] - 2026-12-16

### Added
- **产品与设计规范双基线同步**（`PRODUCT.md`、`DESIGN.md`、`.impeccable/config.json`）：建立 Impeccable 产品真值文档与 `comp-first` 工作流配置，将 `DESIGN.md` 同步至 `v0.2.3+` 现状（全大写 `YOMUSE`、方案 3 去条化自适应首页、全局 22px 居中弹窗、STRM 工作台与 `/setting` 冻结策略）。
- **首页自定义分组、键盘换卡与防误触确认**（`web/src/pages/dashboard.vue`、`CloudStrmCard.vue`）：配置弹窗 18 项开关按 6 个语义分组呈现并统一 22px 圆角；「恢复默认」升级为两步防呆确认；排序态为同行多卡新增 `← / →` 键盘与触屏换卡按钮；多云空间卡将告警/停用盘置顶、明确展示「另有 N 盘」溢出提示，并在任意时刻刷新失败时提供内联重试入口。
- **STRM 工作台删除护栏、弹窗内联报错与夸克 TV 凭据完善**（`web/src/pages/strm.vue`、`StrmDrawer.vue`、`StrmOpsTab.vue`）：为删除 STRM 规则与网盘账号新增居中二次确认弹窗（删账号提示关联规则数）；校验与保存失败改在弹窗内联展示（并带会话隔离与保存/删除互斥锁防止并发覆写或串错）；夸克 TV（`quarktv`）表单补齐 `Access Token`、`Refresh Token` 与 `HTTPS 续期服务地址` 字段及组合校验；0 账号空态优先引导「先添加网盘」或导入。

### Fixed
- **全仓样式告警清零与键盘无障碍加固**（`yomuse-tokens.scss`、`yomuse-overrides.css`、`common.scss`、`plugin-shell.scss`、`ClassificationImpactPanel.vue`、`SiteImportDialog.vue`、`VerticalNavLayout.vue`）：清零全部 12 处 Impeccable 真实告警（移除渐变文字、3–4px 左侧粗彩条改 1px 瑞士语义细边框、移除布局 `padding` 过渡动画）；补齐全局 `2px solid var(--ym-primary)` `:focus-visible` 焦点环；修复 `StrmDirPickerDialog` 目录树嵌套交互控件与关闭按钮 `aria-label`，以及 `StrmKpiStrip` 无障碍标签丢失实时指标的问题。
- **方案 3 去条化收口、状态映射与等宽数字修正**（`AnalyticsScheduler.vue`、`StrmOpsTab.vue`、`DashboardRecentImports.vue`、`DashboardSystemInfo.vue`、`AnalyticsProcesses.vue`、`AnalyticsMediaStatistic.vue`）：移除后台任务卡残留的 `VProgressLinear` 改为极简等宽百分比；延迟回收站映射后端真实状态（`pending`/`processing`/`trashed`/`undone`/`failed`）并展示 `error_msg`；修复单网盘停用绿点失真、前缀迁移空值未拦截与 `.mono` 无效类名，补齐动态数值 `tabular-nums`。

## [v0.2.3] - 2026-12-16

### Added
- **首页自适应约束布局与方案 3 去条化视觉升级**（`web/src/pages/dashboard.vue`、`web/src/views/dashboard/dashboardGridConfig.ts`、`AnalyticsStorage.vue`、`CloudStrmCard.vue`、`DashboardSubscribeProgress.vue`）：退役自由拉伸的 GridStack（同步卸载 `gridstack` 依赖），改为「预设切换 + 整行拖拽排序 + 同行卡片互换 + 18 项模块开关」居中弹窗配置（顶栏收口为纯图标按钮）；本地存储改用 84px SVG 大圆环 + 分盘胶囊、网盘与 302 改为双列纯排版配额瓷砖、追剧进度改为极简海报缩略图 + 集数与百分比徽章，彻底消除首屏进度条视觉疲劳。
- **多卷存储自动聚合与多云配额缓存**（`internal/dashboard/storage.go`、`internal/dashboard/metrics_linux.go`、`internal/cloudstrm/service.go`）：解析 `/proc/mounts` 与已配置媒体目录，按底层块设备自动合并 Btrfs 同卷多子卷并过滤虚拟/去重 FUSE 挂载（保留 `fuse.mergerfs` 等实体存储），准确聚合多盘总容量与分盘占比；`/api/v1/strm/overview` 接入 10 分钟有界并发多云配额缓存，并支持账号变更失效与取消不毒化缓存。
- **Emby 实时媒体统计、海报墙与正在播放实连**（`internal/system/emby.go`、`internal/system/imgproxy.go`）：接入 Emby/Jellyfin `/Items/Counts`、`/Users/{id}/Views`、`/Items/Latest`、`/Sessions` 实时数据；图片代理支持本地 Emby 完整源站匹配、严格图片路径白名单（仅放行 `Items/*/Images/*`）与跨域重定向防令牌泄漏保护。
- **STRM 统一工作台与多目录定向生成**（`web/src/pages/strm.vue`、`StrmDirPickerDialog.vue`、`StrmDrawer.vue`、`StrmOpsTab.vue`、`StrmKpiStrip.vue`、`internal/cloudstrm/service.go`）：重构为 3 分段工作台（规则与同步 / 网盘与 302 / 维护与回收站），支持网盘多目录单任务原子定向生成与试运行预览、全居中弹窗编辑（零右侧抽屉）、并发开关串行防覆写及完整展示全部待执行延迟删除记录。
- **系统设置与 GitHub Token 兼容接口补齐**（`internal/system/system.go`、`internal/system/compat.go`）：扩展 `GET/POST /api/v1/system/env` 覆盖 CookieCloud、重命名模板、订阅间隔等已迁入环境键并按类型解码；新增 `GET /api/v1/github/auth/status`、`POST /api/v1/github/auth/manual`、`DELETE /api/v1/github/auth/token` 脱敏管理接口，以及 `GET /api/v1/system/settings`（含嵌套敏感字段递归脱敏）、`GET /api/v1/notification/channels` 与 `GET /api/v1/system/ruletest` 查询参数适配。

### Fixed
- **全站品牌大写统一与侧边栏极简状态**：将前端文案、标题、PWA 清单与后端展示字段统一为全大写 `YOMUSE`；侧边栏底部压缩为单行呼吸灯状态（`EngineStatusCard.vue`）。
- **SPA 静态入口防缓存与 4xx/5xx 诊断日志**（`cmd/yomuse/main.go`、`web/src/utils/federationLoader.ts`）：对 `index.html`、`service-worker.js`、`manifest.webmanifest` 下发 `Cache-Control: no-cache, no-store, must-revalidate`；短路已剪枝的 `plugin/remotes` 幽灵请求并新增异常响应日志中间件。
- **Codex 发版前审查安全与健壮性修复**：移除 `GET /api/v1/system/runscheduler` 防止跨站触发任务；`SaveAccount` 更新网盘单字段凭据时改为解密合并保留同级密钥（同时修正 `quark_tv` 映射为 `refresh_token`）；修复目录选择器空值搜索崩溃、乱序请求竞态与跨账号选目录丢账号 ID 问题；Emby 失败改返 502 不再伪装空库、全禁用时不再隐式回退旧 `EMBY_HOST`；不支持的 `*/manage` 写/测操作显式返回 501；补齐主按钮 `--ym-primary-ink` 对比度、移除全局 `VSwitch` 的 `!important` 并完善键盘无障碍语义。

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
