# YOMUSE 单文件 `.js` 脚本扩展指南（v3）

> 本指南同时面向人类开发者与 AI 助手：把本文件直接喂给任意 AI，描述你的自动化需求，即可生成可通过 URL 安装或放进 `/data/tools/` 热加载运行的 YOMUSE 单文件脚本。

---

## 1. 设计理念：单文件热加载 · 知情授权

YOMUSE 脚本引擎采用**「单文件即插件、知情授权后放手执行」**模式，运行在 NAS 服务端后台（用于自动化控制 qB/TR、文件硬链、订阅、Emby、站点和通知，**不是浏览器网页脚本**），零外部依赖、零容器重启、热加载生效：

- **三档透明权限声明**：
  - **常规**：`qb.write`、`tr.write`、`subscribes.write`、`sites.write`、`emby.write`、`fs.read`、`http.extended`
  - **扩展写**：`downloader.add`、`fs.write`
  - **高危**（前端标红强提示，安装与权限升级更新均需人工勾选确认）：`downloader.delete`、`fs.delete`
- **不卡脖子**：不设全局高危总开关、不设目录白名单枷锁、不设人工次数熔断上限；用户审查代码/Diff 并确认授权后，脚本即可完整发挥能力（仅保留防空路径/根目录 `/` 误删等最低防呆保护，以及随时可用的 Dry-Run 模拟试跑）。
- **核心边界**：系统 Shell 命令执行、SQLite 数据库直连以及站点 Cookie / 媒体服务器 API Key 凭据始终由 Go 内核托管，不暴露明文给脚本。

---

## 2. 安装、分发与更新机制

1. **URL 一键预检安装**（工具箱右上角 `URL 安装 / 更新`）：
   - 粘贴任意 `.js` 直链（自动将 GitHub `blob` 转为 `raw`，单文件 ≤ 256 KB）。
   - 系统拉取后先只读解析元数据与声明权限，展示完整源码与新旧版本行级 Diff，确认后落盘至 `/data/tools/<id>.js` 并热加载。
   - 若脚本申请高危权限（`downloader.delete` / `fs.delete`）或更新时新增权限，弹窗会**标红告警并要求手动勾选确认**。
2. **`scripts.json` 去中心化社区源**：
   - 在安装中心「发现脚本源」粘贴一个或多个 `scripts.json` 索引地址即可搜索、对比版本并预检安装，不绑定中心服务器。
3. **目录热加载与网页编写**：
   - 把 `<id>.js` 放入 `/data/tools/` 并刷新工具箱，或在网页「+ 新增脚本工具」选用内置模板、在线编辑并用 Dry-Run 试跑验证。

---

## 3. 脚本结构规范（单文件 ≤ 256 KB）

文件名与 `exports.meta.id` 须为 `2~48` 位小写字母、数字、下划线或连字符（`^[a-z0-9][a-z0-9_-]{1,47}$`），至少导出 `exports.run`、`exports.onEvent`、`exports.onWebhook`、`exports.view` 之一。可选支持顶部注释头 `// ==YoMuseScript==`：

```js
// ==YoMuseScript==
// @version 1.0.0
// @author demo_user
// @category 下载控制
// @homepage https://example.test/yomuse-scripts
// @updateURL https://raw.githubusercontent.com/example/yomuse-scripts/main/demo.js
// @minYomuse 0.5.0
// ==/YoMuseScript==

exports.meta = {
  id: 'torrent_classifier',
  name: '种子自动分类打标',
  meta: 'QB + TR · 脚本扩展',
  description: '推种入队瞬间按关键字自动分配下载器标签与限速。',
  icon: 'mdi-tag-multiple-outline',
  tone: 'amber',                       // sky | emerald | amber | rose | slate
  version: '1.0.0',
  author: 'demo_user',
  category: '下载管理',
  update_url: '',
  schedule: '',                        // 可选 5 位标准 Cron
  events: ['download.added'],          // download.added | transfer.done | subscribe.completed | emby.webhook
  webhook: false,                      // true 时分配独立鉴权 /api/v1/toolbox/scripts/<id>/hook
  permissions: ['qb.write', 'tr.write'],
  timeout_sec: 30,                     // 默认 30，上限 120
}
```

---

## 4. 可用接口（`ctx.*`）与三档权限表

| 接口 | 权限档位 / 名称 | 说明 |
|---|---|---|
| `ctx.config` / `ctx.env` / `ctx.kv.*` / `ctx.notify.send` / `ctx.log` | 只读 / 无需 | 配置、`{ version, strm_enabled }`、单脚本 1MB 持久化 KV、通知与日志 |
| `ctx.http.get / post / request` | 常规（默认 30 次 / `http.extended` 200 次） | 受控 HTTP 请求，单响应 ≤ 2 MB |
| `ctx.download.listClients()` | 无需 | 列出已启用 QB / TR 下载器名称、类型与默认标记（不含密码） |
| `ctx.qb.listTorrents()` / `ctx.qb.isHRProtected(hash)` | 无需 | 读取 qB 队列摘要 / 可选查询指定 hash 是否命中 H&R 或豁免规则 |
| `ctx.qb.setCategory / addTags / removeTags / pause / resume / setLimit` | 常规 · `qb.write` | 修改 qB 分类、标签、启停与限速 |
| `ctx.tr.listTorrents()` / `ctx.tr.isHRProtected(hash)` | 无需 | 读取 Transmission 队列摘要 / 可选查询 H&R 保护状态 |
| `ctx.tr.setLabels / pause / resume / setLimit` | 常规 · `tr.write` | 修改 Transmission 标签、启停与限速（字节/秒自动转 KB/s） |
| `ctx.qb.addTorrent(opts)` / `ctx.tr.addTorrent(opts)` | 扩展写 · `downloader.add` | 向 QB / TR 推送 `http(s)://` 或 `magnet:` 种子 |
| `ctx.qb.remove(hashes, opts?)` / `ctx.tr.remove(hashes, opts?)` | **高危 · `downloader.delete`** | 删除种子任务；`opts` 支持 `{ deleteFiles: false, respectHR: false }`（同时兼容 `delete_files` / `respect_hr`），开启 `respectHR: true` 时自动跳过 H&R 与保种豁免任务；Dry-Run 拦截并写审计日志 |
| `ctx.fs.list(dir)` / `stat(path)` / `readText(path)` | 常规 · `fs.read` | 读取目录列表、文件信息与文本内容（`readText` 单次上限 16MB 防 OOM） |
| `ctx.fs.writeText(path, text)` / `mkdir(dir)` / `rename(old, new)` / `link(src, dst)` / `copy(src, dst)` | 扩展写 · `fs.write` | 写文本、建目录、重命名、硬链接与流式复制（Dry-Run 拦截） |
| `ctx.fs.remove(path, { recursive? })` | **高危 · `fs.delete`** | 删除文件或目录（支持可选 `{ recursive: true }`，仅防呆拦截根目录 `/`；Dry-Run 拦截并写审计日志） |
| `ctx.subscribes.list()` | 无需 | 只读读取追剧订阅列表 |
| `ctx.subscribes.create / updateState / update / delete` | 常规 · `subscribes.write` | 新建、改状态（`R`/`S`/`P`）、改过滤/洗版/集数规则或删除订阅 |
| `ctx.sites.list()` / `getTraffic()` / `setEnabled(id, enabled)` | 无 / 常规 · `sites.write` | 读取站点非敏感信息与流量统计 / 切换站点开关 |
| `ctx.transfer.listHistory(limit?)` | 无需 | 读取最近整理入库历史（默认 30，上限 200） |
| `ctx.tmdb.search(q, type?)` / `get(path, query?)` | 无需 | 查询 TMDB 中文搜索与元数据 |
| `ctx.emby.stats()` / `get(path)` / `refresh(path?)` / `post(path, body)` | 无 / 常规 · `emby.write` | 读取统计、查询/刷新 Emby，或提交相对路径 JSON POST 写回元数据（API Key 留在内核） |
| `ctx.text.pinyin(str, opts?)` / `t2s(str)` / `s2t(str)` | 无需 | Go 内置零依赖中文拼音与繁简转换 |

---

## 5. 声明式工作台协议（零 XSS `exports.view` + `exports.onAction`）

脚本可导出 `exports.view(ctx)` 返回纯 JSON 视图描述（标题、副标题、提示条、KPI、可搜索表格、带二次确认的动作按钮），由前端原生安全渲染（不执行脚本 HTML/JS，零 XSS）；点击动作时调用 `exports.onAction(actionId, payload, ctx)` 并自动刷新面板。

---

## 6. Webhook 鉴权与 Dry-Run 模拟试跑

- **独立鉴权 Webhook**：导出 `exports.onWebhook(req, ctx)` 保存后自动签发 `ym_sk_*` 加密密钥，支持 `?token=` 或 `X-Webhook-Token` 校验。
- **Dry-Run 模拟试跑**：编辑器内「事件 / Webhook 模拟试跑」默认开启安全演练，既校验 `permissions` 又拦截所有写/删操作并打印 `[DRY-RUN]` 意图日志，调试无忧。
