# YoMuse 单文件 `.js` 沙箱脚本工具指南

> 本指南同时面向人类开发者与 AI 助手：把本文件直接喂给任意 AI，描述你想要的自动化需求，即可生成可直接放进 YoMuse 运行的单文件 `.js` 脚本工具。

---

## 1. 使用与分享流程

1. **自己立刻用（无需编译、无需重启容器）**：
   - **网页新增**：打开 `工具箱` → 点击右上角 **`+ 新增脚本工具`** → 可选择内置模板、直接粘贴代码或上传本地 `.js` 文件 → 点 **`试跑一次`** 验证无误 → **`保存并加载`**。
   - **目录热加载**：直接把 `<id>.js` 放入数据目录 **`/data/tools/`**（例如 Docker 映射的 `./data/tools/my_tool.js`），刷新工具箱页面即自动识别并渲染卡片与配置表单。
2. **顺手提 PR 贡献给社区**：
   - 脚本单文件无外部依赖，直接把验证通过的 `.js` 文件按示例格式提 PR 即可分享给其他 YoMuse 用户。

---

## 2. 脚本结构规范（单文件 ≤ 256 KB）

文件名与 `exports.meta.id` 须为 `2~48` 位小写字母、数字、下划线或连字符（`^[a-z0-9][a-z0-9_-]{1,47}$`），且不能与内置工具 ID 冲突。

```js
exports.meta = {
  id: 'my_demo_tool',                // 唯一标识，对应 /data/tools/my_demo_tool.js
  name: '我的自动化小工具',            // 卡片标题
  meta: '自定义 · 脚本扩展',           // 卡片副标题
  description: '一句话说明工具用途。',  // 卡片正文说明
  icon: 'mdi-script-text-outline',   // 可选 mdi-* 图标名
  tone: 'sky',                       // 图标色调：sky | emerald | amber | rose | slate
  schedule: '0 9 * * *',             // 可选 5 位标准 Cron（留空表示仅手动按需执行）
  schedule_text: '每日 09:00',        // 可选角标文案
  timeout_sec: 30,                   // 可选超时秒数（默认 30，上限 120）
}

// 声明配置项 -> 前端自动渲染居中配置弹窗，零 Vue 代码
exports.schema = [
  { key: 'api_url', label: '目标接口地址', type: 'text', default: 'http://192.168.1.10:5244', placeholder: 'http://192.168.1.10:5244' },
  { key: 'token',   label: '访问令牌',     type: 'password', hint: '后端 AES-256-GCM 加密存储，留空保存保持原密钥' },
  { key: 'limit',   label: '单次上限',     type: 'number', default: 20 },
  { key: 'mode',    label: '运行模式',     type: 'select', default: 'fast', options: ['fast', 'full'] },
  { key: 'paths',   label: '多行参数',     type: 'textarea', default: '/movies\n/tv' },
  { key: 'notify',  label: '推送系统通知', type: 'switch', default: true },
]

// 主执行入口（同步风格，直接返回回执对象）
exports.run = function (ctx) {
  ctx.log('开始执行...')
  return {
    summary: '执行完成：处理 2 项',
    short_summary: '完成 2 项',       // 可选，显示在卡片左下角
    level: 'success',                // success | info | warning | error
    items: [                         // 可选，渲染在双列居中执行结果弹窗中
      { label: '条目 A', status: 'ok', badge: '成功', detail: 'HTTP 200' },
      { label: '条目 B', status: 'skip', badge: '跳过', detail: '无变更' },
    ],
  }
}
```

---

## 3. 沙箱可用白名单接口（`ctx.*`）

YoMuse 使用纯 Go `goja` 沙箱执行脚本，**不提供** Node.js `require`、宿主机文件系统、Shell 命令或原始 SQLite 访问；所有外部交互通过以下受控接口完成：

| 接口 | 说明与限制 |
|---|---|
| `ctx.config` | 合并默认值与用户已保存配置的只读对象（`password` 字段在沙箱内自动注入真实值，API 永不回显明文） |
| `ctx.env` | `{ version, strm_enabled }` 只读运行环境信息 |
| `ctx.http.get(url, opts?)` | 发起 HTTP GET，返回 `{ ok, status, headers, text, json }` |
| `ctx.http.post(url, body?, opts?)` | 发起 HTTP POST（对象自动 JSON 序列化） |
| `ctx.http.request({ method, url, headers, body, json, timeout_sec })` | 通用 HTTP 请求；单次运行上限 `30` 次、单响应上限 `2 MB`，禁止访问 `169.254.169.254` 等云元数据地址 |
| `ctx.notify.send(title, text)` | 通过 YoMuse 已配置通知渠道发送通知 |
| `ctx.qb.listTorrents()` | 读取 qBittorrent 队列摘要（含 `hash/name/state/category/tags/tracker/ratio/size/progress/seeding_time`，不含密码） |
| `ctx.subscribes.list()` | 读取追剧订阅摘要（含 `id/name/year/type/tmdbid/season/state/total_episode/lack_episode/last_update`） |
| `ctx.emby.stats()` | 读取 Emby/Jellyfin 媒体统计（`movie_count/tv_count/episode_count/user_count`） |
| `ctx.emby.get(path)` | 对主媒体服务器发起只读相对路径 GET（必须以单个 `/` 开头，由 YoMuse 自动注入 `X-Emby-Token`） |
| `ctx.kv.get(k)` / `set(k, v)` / `del(k)` | 当前脚本专属轻量持久化 KV 存储（单脚本上限 `64 KB`，试跑模式不落盘） |
| `ctx.log(...)` / `warn(...)` / `error(...)` | 记录本次执行日志（当未返回 `items` 时自动在结果弹窗展示） |

---

## 4. 安全与生命周期保证

- **超时强杀**：超过 `timeout_sec`（上限 `120s`）或用户在「管理工具箱」停用该脚本时，沙箱 VM 将被立即中断，绝不阻塞 YoMuse 主服务。
- **配置加密**：脚本的 `ToolScriptConfig:<id>` 配置自动采用 SQLite `enc:v1:` AES-256-GCM 静态加密，删除脚本时同步清除文件、配置、KV 与偏好记录。
- **不介入主热路径**：脚本仅用于手动执行与 Cron 定时巡检，不介入识别、过滤与 302 播放链路。
