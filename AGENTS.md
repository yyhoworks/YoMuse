# YoMuse 工程约定（单一真相源）

> 本文件融合 `YoLink`、`WispBoo`、`YoPlayer`、`YoEmby`、`YoRoute` 的长期工程治理规范，是 `YoMuse` 仓库的最高约束。`CLAUDE.md` 仅作薄桥接指向本文件。

---

## 1. 项目定位与架构边界

- **定位**：面向 NAS 的轻量一体化影视自动化与网盘 STRM 中枢（Go + SQLite 单静态二进制容器，前端经外置 `YOMUSE_WEB_DIST` 静态目录托管，支持 NAS 零重启热更新）。
- **核心引擎分工**：
  - **识别 / 过滤 / RSS 核**：`rust/mp-core-wasm` 极薄封装上游子模块 `third_party/MoviePilot-Rust`（GPL-3.0）编译为 `wasm32-wasip1`，由 `internal/mpcore` 的 `wazero` 并发实例池零 CGO 调用（支持 `set_options(cache_key)` 预热）；仅在规则 + 识别词 + TMDB 全失败时调一次 OpenAI 兼容 LLM JSON 兜底。
  - **网盘 / STRM / 302 播放 / Emby 联动删除核**：仓内自包含 `pkg/cloud`、`pkg/strm`、`pkg/playback`（源自 `YoLink` 抽离的共享内核，按 AGPL-3.0 协议分发，**明确不做网盘上传子系统**，保持职责纯粹）。
  - **PT 索引与站点维护**：V1 接入开源 Prowlarr（Torznab API）+ 原生直连 RSS + 极薄通用 NexusPHP 适配器（CookieCloud 同步、Free/HR 精判、标准站自动签到与站点流量统计，绝不引入 OCR/Playwright）；探索发现支持 TMDB + 腾讯/芒果/B站/咪咕 4 个轻量公开片单源。
  - **本地自动化与防呆能力**：完整覆盖 `CustomReleaseGroups`、`Customization`、`TorrentsPriority`、`category.yaml` 二级分类、本地+网盘双模联动删除（`LinkedMediaDel` + YoLink 云端回收站）、QB 自动站点/媒体标签与分类（`DownloadSiteTag`）、带 `mponly`/`skip_paused`/`exclude_tags`/`max_delete_per_run` 熔断的保种清理（`QBAutoClean`），以及订阅超时换源重搜、删种补搜、洗版单集转全季与长期无更新休眠。
  - **前端底座与导航**：基于 MIT 协议的 `MoviePilot-Frontend` v3.0.0 精简迁入 `web/`（保留原作者 MIT 版权与致谢），内页交互沿用 MP3 原版成熟组件，`dashboard.vue` 重构为 Swiss Columns VI 手册第 06 节布局（4 列柱色点缀 KPI、2:3 海报规格墙、4 步自动化流水线、多云 302 健康状态卡），新增 `strm.vue` 承载网盘全量/指定目录/增量 STRM 生成、缺失修复、入口迁移、302 诊断、4 视图运行日志与联动删除，新增 `toolbox.vue` 承载 7 项原生内置自动化工具；桌面端采用 `1920px` 居中悬浮玻璃左栏（`236px`）+ `56px` 双胶囊悬浮顶栏，侧边栏收口为 **3 组 10 项导航**（顶部 `仪表盘`；`影视与订阅`：`探索发现[推荐/探索/搜索结果]`、`订阅管理[电视剧/电影/追剧日历]`；`整理与网盘`：`下载管理`、`媒体整理`、`文件管理`、`STRM 管理`；`系统`：`工具箱`、`站点管理`、`设定`），仅保留动态待办角标（活跃下载 / 整理失败）。Go 后端按需兼容保留页面实际调用的 `/api/v1/*` 契约。

---

## 2. 非必要不造轮子（复用优先，拒绝空壳抽象）

- **通用能力优先选用许可证兼容的成熟开源方案**（MIT / ISC / Apache-2.0 / 与 AGPL-3.0 兼容的 GPL-3.0），禁止手搓脆弱替代品：
  - Go 侧复用：`wazero`、`modernc.org/sqlite`、`go-qbittorrent`、`golang-tmdb`、`robfig/cron`、`go-telegram/bot`、`pongo2`/`gonja`、`gocc` 等。
  - 前端侧直接复用精简后的 `MoviePilot-Frontend` 既有组件体系（Vue 3 + Vuetify + Pinia + VueUse + FullCalendar + Lucide 图标），并**同步卸载无用重依赖**（如工作流的 `@vue-flow/*`、音乐模块与 `express` 代理等）。
- **严禁设计空壳抽象层**：不为假想的“第二套下载器/多媒体服务器”预造空接口、透传模块或泛化 Manager；仅在存在真实调用方时抽取小而深的接口。

---

## 3. 修改源头、更新即退役旧代码（禁止双轨残留）

- **改源头，禁止外挂补丁**：静态结构、文案、样式与逻辑直接修改所属源模块；禁止复制整页/整模块在副本中微调，禁止新增外挂脚本反复改写 DOM、覆盖同名全局函数或用轮询/观察器掩盖结构错误。
- **更新即退役，禁止双轨并存**：
  - 功能替换或上游前端剪枝落地时，**必须在同一批次彻底删除**已确认无使用者的旧页面、旧路由、旧组件、旧适配函数、旧样式、旧 npm/Go 依赖及废弃类型。禁止注释保留或长期维持两套并行实现。
  - 删除前必须同时核对静态引用与动态引用（路由名、字符串路径、异步组件、i18n 键、接口调用方）；静态“零引用”仅是线索，需人工复核。
  - 仅为兼容旧数据迁移（如 `import-mp3`）或已部署 STRM 签名（继承 `YoLink` 密钥）才允许保留兼容分支，且必须在代码注释中写明**调用方与退役条件**。
- **《旧代码退役清单》制度**：每次替换、剪枝或重构交付末尾，必须附简明《旧代码退役清单》，列出：旧入口/文件/符号、替代位置、引用核对、已删除项、暂留原因与退役条件、验证结果；非替换任务如实写“无退役项”，不为凑数删代码或测试。

---

## 4. 单一职责、单向依赖与反屎山边界

- **Go 模块与并发边界**：
  - HTTP Handler 只负责鉴权、参数解码校验、调用领域模块和映射响应；SQL、事务、文件操作与锁逻辑一律收口在所属业务/存储模块，**禁止把所有业务堆进 `store.go` 或 `main.go`**。
  - 领域间传递强类型结构体与明确错误，不以 `map[string]any` 或 HTTP 状态码充当内部领域契约；JSON/外部协议转换收口在各自 adapter。
  - 后台长任务（RSS 轮询、目录监控、STRM 增量扫、保种清理）必须有单一生命周期归属、有界并发、超时与 `context` 取消；禁止在 HTTP Handler 中起脱离管控的孤儿 goroutine；正确关闭 `rows` 与事务，避免单连接池 SQLite 死锁。
- **文件规模与上游隔离**：
  - 新增或重构的自研 `.go` / `.vue` / `.ts` 文件软上限 **350 行**、硬上限 **550 行**；超限应按真实职责拆分（以降低调用方认知或提升可测性为目的，不做无意义碎拆）。
  - `web/` 中保留的 MP3 上游页面**只减不增**；YoMuse 专属能力（如 `strm.vue`、侧边栏精简装配、Go 后端适配）收口在独立模块，便于后续审计与维护。
- **前端样式与交互红线**：
  - 视觉规范单一真相源为根目录 [`DESIGN.md`](./DESIGN.md)（交互版手册见 [`docs/vi-manual.html`](./docs/vi-manual.html)，采用 **YoMuse Swiss Columns VI v1.0**）。
  - 全部颜色走 `--ym-*` 语义 CSS Token，禁止在页面/业务组件散落硬编码 `#hex`、`!important` 或低 `opacity` 糊弄停用态；品牌字标必须使用锁定后的纯 SVG 矢量路径，禁止依赖系统字体回退；保持无 Emoji 风格，统一使用清晰 SVG 图标，数字指标启用 `tabular-nums`，兼顾桌面端与移动端可读性。

---

## 5. 质量门禁、实测验证与禁弱化基线

- **真实执行受影响层门禁**（未运行或失败严禁宣称已完成）：
  - Rust WASM 改动：`powershell -ExecutionPolicy Bypass -File scripts/build-wasm.ps1`
  - Go 改动：`go vet ./...`、`go test ./...`（并发/锁改动在支持环境补 `go test -race ./...`）
  - 前端改动：`web/` 下执行 `typecheck`、`lint`、`build`（交互/导航改动补浏览器冒烟验证）
  - 仅改文档/规则时核对路径、链接与 diff，不伪造测试结果；未执行、跳过、环境受限与失败须分别如实报告。
- **严禁弱化门禁掩盖问题**：禁止为让检查变绿而刷新基线、放宽 lint/eslint/clippy 规则、扩大忽略列表、弱化测试断言或删掉有效回归测试。
- **测试写行为不写死源码**：新测试优先验证真实业务行为、边界条件（洗版、全季/单集防重、HR 锁、取消/竞态、持久化恢复），禁止写仅复述源码字符串的无效断言。

---

## 6. 隐私卫生、Git 交付与部署规范

- **隐私与开源合规（按随时开源标准执行）**：
  - 严禁写入真实 IP、公网域名、宽带/设备信息、真实 PT 站点名、Cookie/Token/API Key、本机绝对路径与系统用户名；示例统一使用 `192.168.1.x` / `example.test` / `DemoPT-*` / `demo_user`。
  - 严禁将编译产物（`.wasm`、可执行文件、`dist/`、`web/dist/`、`release/`、`*.db*`）提交入 Git 历史。
  - 若公开分发，整体遵循 **AGPL-3.0**，完整保留 `MoviePilot-Rust`（GPL-3.0）、`MoviePilot-Frontend`（MIT）、`YoLink`（AGPL-3.0）及第三方许可声明，并同步公开 `rust/mp-core-wasm` 构建源码；**严禁拷贝 GPL-2.0-only 代码（如 `autobrr`）**。
- **Git 交付与交接**：
  - 一主题一提交，开工前必查 `git status --short` 并保护既有未提交工作；提交前完成自审与门禁验证（发版前按偏好交 Codex 只读审查）。
  - 每次实质改动验证后静默更新 `.review/HANDOFF.md`（不入库）。
- **发布与群晖部署收尾**：
  - 私有仓走本地交叉编译与 `gh release create`，严禁新增自动触发消耗免费 Actions 额度的 workflow。
  - 群晖 NAS 滚动部署并验活（`healthy`、`restarts=0`、核心页面/接口正常）后，自动清理不再使用的历史 Docker 镜像与悬空镜像；本地已验收发布快照保留最新 2 份，GitHub Releases 保留最新 3 个正式版。
