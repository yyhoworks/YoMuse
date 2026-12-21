# YOMUSE 单文件 `.js` 沙箱脚本工具指南（v2）

> 本指南同时面向人类开发者与 AI 助手：把本文件直接喂给任意 AI，描述你想要的自动化需求，即可生成可直接放进 YOMUSE 运行的单文件 `.js` 脚本工具。

---

## 1. 使用与分享流程

1. **零依赖热加载（无需编译、无需重启容器）**：
   - **网页新增**：打开 `工具箱` → 点击 **`+ 新增脚本工具`** → 选用 6 个官方实战模板、粘贴代码或导入本地 `.js` → 切到 **`事件 / Webhook 模拟试跑`** 在 Dry-Run 下验证 → **`保存并热加载`**。
   - **目录热加载**：直接把 `<id>.js` 放入数据目录 **`/data/tools/`**，刷新工具箱即自动识别。
2. **安全透明**：所有写入能力必须显式声明在 `exports.meta.permissions` 中，并在卡片与「触发器与安全权限」面板中明示；磁盘读写、Shell 命令、数据库直连与删除种子永久禁止。

---

## 2. 脚本结构规范（单文件 ≤ 256 KB）

文件名与 `exports.meta.id` 须为 `2~48` 位小写字母、数字、下划线或连字符（`^[a-z0-9][a-z0-9_-]{1,47}$`），至少导出 `exports.run`、`exports.onEvent`、`exports.onWebhook` 之一。

```js
exports.meta = {
  id: 'torrent_classifier',
  name: '种子自动分类打标',
  meta: 'qB 规则 · 脚本扩展',
  description: '推种入队瞬间按关键字自动分配 qB 分类、标签与限速。',
  icon: 'mdi-tag-multiple-outline',
  tone: 'amber',                       // sky | emerald | amber | rose | slate
  schedule: '',                        // 可选 5 位标准 Cron
  events: ['download.added'],          // 可选事件：download.added | transfer.done | subscribe.completed | emby.webhook
  webhook: false,                      // 可选：true 时自动分配独立鉴权 /api/v1/toolbox/scripts/<id>/hook
  permissions: ['qb.write'],           // 可选权限：qb.write | subscribes.write | http.extended
  timeout_sec: 30,                     // 默认 30，上限 120
}

exports.schema = [
  { key: 'anime_cat', label: '动画默认分类', type: 'text', default: 'anime' },
  { key: 'remux_tag', label: '高码率标签', type: 'text', default: '4K-REMUX' },
]

exports.onEvent = function (ev, ctx) {
  const name = String(ev.title || ev.name || '')
  if (/2160p|4K|REMUX/i.test(name) && ev.hash) {
    ctx.qb.addTags(ev.hash, [String(ctx.config.remux_tag || '4K-REMUX')])
  }
  return { summary: '处理完成：' + name }
}
```

---

## 3. 沙箱可用接口（`ctx.*`）

| 接口 | 所需权限 | 说明与限制 |
|---|---|---|
| `ctx.config` / `ctx.env` | 无需 | 只读持久化配置（`password` 自动注入）与 `{ version, strm_enabled }` |
| `ctx.http.get / post / request` | 默认 30 次 / `http.extended` 200 次 | 受控 HTTP，单响应 ≤ 2 MB，屏蔽云元数据 SSRF |
| `ctx.notify.send(title, text)` | 无需 | 复用 YOMUSE 已配置通知渠道 |
| `ctx.qb.listTorrents()` | 无需 | 只读读取 qB 队列摘要 |
| `ctx.qb.setCategory / addTags / removeTags / pause / resume / setLimit` | `qb.write` | 受控 qB 写入（永久不包含删除种子能力） |
| `ctx.subscribes.list()` | 无需 | 只读读取追剧订阅列表 |
| `ctx.subscribes.create(opts)` / `updateState(id, state)` | `subscribes.write` | 新建订阅或切换状态（`R` / `S` / `P`） |
| `ctx.sites.getTraffic()` | 无需 | 读取最近同步的站点上传、下载与分享率 |
| `ctx.transfer.listHistory(limit?)` | 无需 | 读取最近整理入库历史（默认 30 条，上限 200） |
| `ctx.tmdb.search(query, type?)` / `ctx.tmdb.get(path, query?)` | 无需 | 查询 TMDB 中文搜索与只读元数据 |
| `ctx.emby.stats()` / `get(path)` / `refresh(path?)` | 无需 | 读取 Emby 统计、只读相对路径 API 或触发媒体库刷新 |
| `ctx.text.pinyin(str, { style, sep })` / `t2s(str)` / `s2t(str)` | 无需 | Go 内置零依赖中文拼音（`normal` / `first_letter` / `tone`）与繁简转换 |
| `ctx.kv.get / set / del` | 无需 | 单脚本隔离持久化 KV（上限 `1 MB`，Dry-Run 不落盘） |
| `ctx.log / warn / error` | 无需 | 记录执行日志并在回执/模拟试跑器展示 |

---

## 4. Webhook 鉴权与 Dry-Run 模拟试跑

- **独立鉴权 Webhook**：导出 `exports.onWebhook(req, ctx)` 保存后，系统自动签发 `ym_sk_*` 加密密钥（AES-256-GCM 静态存储，支持随时重置），调用时通过 `?token=` 或请求头 `X-Webhook-Token` 常量时间校验。
- **Dry-Run 模拟试跑**：编辑器内「事件 / Webhook 模拟试跑」默认开启安全演练，既会严格校验 `permissions`，又会拦截所有写入调用并打印 `[DRY-RUN]` 意图日志，避免误改真实 qB 或订阅。
