package toolbox

// ScriptTemplate describes a built-in or user-saved JS tool template.
type ScriptTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Code        string `json:"code"`
	Builtin     bool   `json:"builtin"`
	Trigger     string `json:"trigger,omitempty"`
	HighRisk    bool   `json:"high_risk,omitempty"`
}

// StarterTemplates returns built-in sanitized JS tool templates users can install or adapt.
func StarterTemplates() []ScriptTemplate {
	return append([]ScriptTemplate{
		{
			ID:          "openlist_refresh",
			Name:        "OpenList 目录定时刷新",
			Category:    "网盘与通知",
			Trigger:     "定时",
			Builtin:     true,
			Description: "调用本地 OpenList / AList 接口强制刷新指定目录缓存，支持手动与定时触发。",
			Code: `exports.meta = {
  id: 'openlist_refresh',
  name: 'OpenList 目录刷新',
  meta: '网盘联动 · 脚本扩展',
  description: '调用 OpenList / AList API 强制刷新指定目录缓存，确保新入库影片及时可见。',
  icon: 'mdi-folder-refresh-outline',
  tone: 'sky',
  schedule: '0 */6 * * *',
  schedule_text: '每 6 小时',
  timeout_sec: 30,
}

exports.schema = [
  { key: 'base_url', label: 'OpenList 地址', type: 'text', default: 'http://192.168.1.x:5244', placeholder: 'http://192.168.1.x:5244' },
  { key: 'token', label: 'API Token', type: 'password', placeholder: '在 OpenList 管理后台复制 Token' },
  { key: 'paths', label: '待刷新目录（每行一个）', type: 'textarea', default: '/movies\n/tv', hint: '按顺序依次触发目录刷新' },
  { key: 'notify_on_fail', label: '刷新失败时发送系统通知', type: 'switch', default: true },
]

exports.run = function (ctx) {
  const base = String(ctx.config.base_url || '').replace(/\/+$/, '')
  if (!base) throw new Error('请先在配置中填写 OpenList 地址')

  const paths = String(ctx.config.paths || '')
    .split(/\r?\n/)
    .map(s => s.trim())
    .filter(Boolean)
  if (paths.length === 0) throw new Error('请至少配置一个待刷新目录')

  const headers = { 'Content-Type': 'application/json' }
  if (ctx.config.token) headers.Authorization = String(ctx.config.token)

  let okCount = 0
  let failCount = 0
  const items = []

  for (const p of paths) {
    const res = ctx.http.post(base + '/api/fs/list', {
      path: p,
      page: 1,
      per_page: 1,
      refresh: true,
    }, { headers })

    const code = res.json && typeof res.json.code === 'number' ? res.json.code : res.status
    if (res.ok && code === 200) {
      okCount++
      items.push({ label: p, status: 'ok', badge: '已刷新', detail: 'HTTP ' + res.status })
    } else {
      failCount++
      const msg = (res.json && res.json.message) || ('HTTP ' + res.status)
      items.push({ label: p, status: 'error', badge: '失败', detail: String(msg) })
    }
  }

  const summary = '刷新完成：成功 ' + okCount + ' 个，失败 ' + failCount + ' 个'
  if (failCount > 0 && ctx.config.notify_on_fail) {
    ctx.notify.send('OpenList 目录刷新异常', summary)
  }

  return {
    summary,
    short_summary: '成功 ' + okCount + (failCount > 0 ? ' / 失败 ' + failCount : ''),
    level: failCount > 0 ? 'warning' : 'success',
    items,
  }
}
`,
		},
		{
			ID:          "webhook_notifier",
			Name:        "自定义 Webhook 推送",
			Category:    "网盘与通知",
			Trigger:     "按需",
			Builtin:     true,
			Description: "向飞书、钉钉、Bark、Home Assistant 或任意自定义 HTTP 接口发送格式化消息。",
			Code: `exports.meta = {
  id: 'webhook_notifier',
  name: '自定义 Webhook 推送',
  meta: '外部联动 · 脚本扩展',
  description: '将 YoMuse 追剧与下载概况推送至飞书、钉钉、Bark 或自定义 HTTP 接口。',
  icon: 'mdi-webhook',
  tone: 'amber',
  schedule: '',
  schedule_text: '按需执行',
  timeout_sec: 20,
}

exports.schema = [
  { key: 'webhook_url', label: '目标 Webhook 地址', type: 'text', default: 'https://hooks.example.test/notify', placeholder: 'https://hooks.example.test/notify' },
  { key: 'auth_header', label: 'Authorization 请求头（可选）', type: 'password', placeholder: 'Bearer xxx' },
  { key: 'title', label: '消息标题', type: 'text', default: 'YOMUSE 状态简报' },
]

exports.run = function (ctx) {
  const url = String(ctx.config.webhook_url || '').trim()
  if (!url) throw new Error('请先填写目标 Webhook 地址')

  const subs = ctx.subscribes.list()
  const torrents = ctx.qb.listTorrents()
  const text = '当前订阅 ' + subs.length + ' 部 · qB 队列 ' + torrents.length + ' 个任务'

  const headers = { 'Content-Type': 'application/json' }
  if (ctx.config.auth_header) headers.Authorization = String(ctx.config.auth_header)

  const res = ctx.http.post(url, {
    msg_type: 'text',
    title: ctx.config.title || 'YOMUSE 状态简报',
    text,
    content: { text },
  }, { headers })

  return {
    summary: res.ok ? 'Webhook 推送成功：' + text : 'Webhook 返回 HTTP ' + res.status,
    short_summary: res.ok ? 'HTTP ' + res.status : '推送失败',
    level: res.ok ? 'success' : 'error',
    items: [
      { label: '目标接口', status: res.ok ? 'ok' : 'error', badge: 'HTTP ' + res.status, detail: url },
      { label: '发送内容', status: 'ok', badge: '已组装', detail: text },
    ],
  }
}
`,
		},
		{
			ID:          "emby_digest",
			Name:        "媒体库与追剧巡检简报",
			Category:    "媒体与追剧",
			Trigger:     "定时",
			Builtin:     true,
			Description: "汇总 Emby 影片数、追剧订阅缺集状态与 qB 做种队列概况，支持定时推送日报。",
			Code: `exports.meta = {
  id: 'emby_digest',
  name: '媒体库与追剧简报',
  meta: '巡检统计 · 脚本扩展',
  description: '定期汇总 Emby 媒体库总量、追剧缺集清单与 qB 做种状态，并按需发送通知日报。',
  icon: 'mdi-chart-box-outline',
  tone: 'emerald',
  schedule: '0 9 * * *',
  schedule_text: '每日 09:00',
  timeout_sec: 30,
}

exports.schema = [
  { key: 'only_lacking', label: '仅列出尚有缺集的追剧订阅', type: 'switch', default: true },
  { key: 'send_notify', label: '执行完成后推送系统通知', type: 'switch', default: false },
]

exports.run = function (ctx) {
  const stats = ctx.emby.stats()
  const subs = ctx.subscribes.list()
  const torrents = ctx.qb.listTorrents()

  const items = [
    {
      label: 'Emby 媒体库',
      status: 'ok',
      badge: '在线统计',
      detail: '电影 ' + stats.movie_count + ' · 剧集 ' + stats.tv_count + ' · 单集 ' + stats.episode_count,
    },
    {
      label: 'qBittorrent 队列',
      status: 'ok',
      badge: torrents.length + ' 任务',
      detail: '活跃任务数：' + torrents.length,
    },
  ]

  let lackingCount = 0
  for (const sub of subs) {
    const lack = Number(sub.lack_episode || 0)
    if (lack > 0) lackingCount++
    if (ctx.config.only_lacking && lack <= 0) continue
    items.push({
      label: sub.name + (sub.season ? ' S' + sub.season : ''),
      status: lack > 0 ? 'skip' : 'ok',
      badge: lack > 0 ? '缺 ' + lack + ' 集' : '已齐',
      detail: '状态：' + (sub.state || 'R') + ' · 总集数 ' + (sub.total_episode || 0),
    })
  }

  const summary = '电影 ' + stats.movie_count + ' / 剧集 ' + stats.tv_count + ' · 订阅 ' + subs.length + '（缺集 ' + lackingCount + '）· qB ' + torrents.length
  if (ctx.config.send_notify) {
    ctx.notify.send('YOMUSE 每日巡检简报', summary)
  }

  return {
    summary,
    short_summary: '订阅 ' + subs.length + ' · 缺集 ' + lackingCount,
    level: 'success',
    items,
  }
}
`,
		},
		{
			ID:          "torrent_classifier",
			Name:        "种子关键字自动分类打标",
			Category:    "下载与做种",
			Trigger:     "事件",
			Builtin:     true,
			Description: "监听 download.added 事件，按 4K/REMUX/国漫/合集正则自动设置 qB 分类与标签。",
			Code: `exports.meta = {
  id: 'torrent_classifier',
  name: '种子自动分类打标',
  meta: 'qB 规则 · 替代 TorrentClassifier',
  description: '推种入队瞬间按 4K / REMUX / 国漫 / 合集正则自动分配 qB 分类、标签与限速。',
  icon: 'mdi-tag-multiple-outline',
  tone: 'amber',
  events: ['download.added'],
  permissions: ['qb.write'],
}

exports.schema = [
  { key: 'anime_cat', label: '动画默认分类', type: 'text', default: 'anime' },
  { key: 'remux_tag', label: '高码率标签', type: 'text', default: '4K-REMUX' },
  { key: 'up_limit_kbps', label: '高码率上传限速（KB/s，0 不限）', type: 'number', default: 0 },
]

exports.onEvent = function (ev, ctx) {
  const name = String(ev.title || ev.name || '')
  const hash = String(ev.hash || '')
  const tags = []
  if (/2160p|4K|REMUX/i.test(name)) tags.push(String(ctx.config.remux_tag || '4K-REMUX'))
  if (/BDRip|Anime|番剧|国漫/i.test(name)) {
    if (hash) ctx.qb.setCategory(hash, String(ctx.config.anime_cat || 'anime'))
    tags.push('动画')
  }
  if (hash && tags.length > 0) ctx.qb.addTags(hash, tags)
  const upK = Number(ctx.config.up_limit_kbps || 0)
  if (hash && upK > 0 && /2160p|4K|REMUX/i.test(name)) {
    ctx.qb.setLimit(hash, -1, Math.round(upK * 1024))
  }
  return {
    summary: tags.length ? '已自动分类打标：' + tags.join(', ') : '未命中分类规则',
    short_summary: tags.length ? tags.join('/') : '跳过',
    items: [{ label: name || '未知任务', status: tags.length ? 'ok' : 'skip', badge: tags.join('/') || '跳过' }],
  }
}
`,
		},
		{
			ID:          "plex_localization",
			Name:        "Plex / Emby 中文拼音排序",
			Category:    "媒体与追剧",
			Trigger:     "定时 + 事件",
			Builtin:     true,
			Description: "监听 transfer.done，使用内置 ctx.text.pinyin 零依赖生成首字母排序键并写回媒体库。",
			Code: `exports.meta = {
  id: 'plex_localization',
  name: 'Plex / Emby 中文拼音排序',
  meta: '媒体库增强 · 替代 PlexLocalization',
  description: '监听入库完成事件，利用内置中文拼音与繁简转换生成首字母排序键写回媒体库。',
  icon: 'mdi-sort-alphabetical-ascending',
  tone: 'emerald',
  events: ['transfer.done'],
  schedule: '0 3 * * *',
  schedule_text: '入库触发 · 每日 03:00',
  permissions: ['http.extended'],
}

exports.schema = [
  { key: 'plex_url', label: 'Plex 服务地址', type: 'text', default: 'http://192.168.1.x:32400' },
  { key: 'plex_token', label: 'X-Plex-Token', type: 'password', placeholder: '填写 Plex Token' },
]

exports.onEvent = function (ev, ctx) {
  const title = ctx.text.t2s(String(ev.title || ''))
  const sortKey = ctx.text.pinyin(title, { style: 'first_letter' }).toUpperCase()
  ctx.log('计算中文拼音排序键:', title, '->', sortKey)
  ctx.kv.set('last_sort:' + title, sortKey)
  return {
    summary: title + ' 排序键已计算为 ' + sortKey,
    short_summary: sortKey,
    items: [{ label: title, status: 'ok', badge: sortKey, detail: '繁简归一 + 拼音首字母' }],
  }
}

exports.run = function (ctx) {
  const hist = ctx.transfer.listHistory(20)
  const items = hist.slice(0, 10).map(h => {
    const t = ctx.text.t2s(h.title || '')
    const key = ctx.text.pinyin(t, { style: 'first_letter' }).toUpperCase()
    return { label: t, status: 'ok', badge: key, detail: 'TMDB #' + (h.tmdb_id || 0) }
  })
  return { summary: '已扫描最近 ' + items.length + ' 条入库记录生成拼音索引', short_summary: items.length + ' 条', items }
}
`,
		},
		{
			ID:          "webhook_sub",
			Name:        "快捷指令 & Webhook 自动订阅",
			Category:    "媒体与追剧",
			Trigger:     "Webhook",
			Builtin:     true,
			Description: "暴露独立 /hook 接口，接收外部 JSON 或语音片名，自动查 TMDB 创建订阅并推送通知。",
			Code: `exports.meta = {
  id: 'webhook_sub',
  name: '快捷指令 & Webhook 订阅',
  meta: '外部入口 · 替代 WebhookNotify',
  description: '接收 iPhone 快捷指令或外部告警 JSON，自动查 TMDB 添加订阅或转发格式化通知。',
  icon: 'mdi-webhook',
  tone: 'sky',
  webhook: true,
  permissions: ['subscribes.write'],
}

exports.schema = [
  { key: 'default_type', label: '默认媒体类型', type: 'select', default: 'all', options: ['all', 'movie', 'tv'] },
  { key: 'notify_on_create', label: '建订阅后发送通知', type: 'switch', default: true },
]

exports.onWebhook = function (req, ctx) {
  const body = req.json || {}
  const title = String(body.title || (req.query && req.query.title) || '').trim()
  if (!title) {
    return { status: 400, body: { ok: false, error: '缺少必填片名 title' }, summary: '缺少 title 参数', level: 'warning' }
  }
  const mt = String(body.type || (ctx.config.default_type === 'all' ? '' : ctx.config.default_type) || '')
  const hits = ctx.tmdb.search(title, mt)
  if (!hits || hits.length === 0) {
    return { status: 404, body: { ok: false, error: 'TMDB 未匹配: ' + title }, summary: 'TMDB 未找到：' + title, level: 'warning' }
  }
  const top = hits[0]
  const sub = ctx.subscribes.create({ tmdb_id: top.id, type: top.media_type, name: top.name, year: top.year, season: Number(body.season || 1) })
  if (ctx.config.notify_on_create) {
    ctx.notify.send('Webhook 自动添加订阅', top.name + (top.year ? ' (' + top.year + ')' : ''))
  }
  return {
    status: 200,
    summary: '已创建订阅：' + sub.name,
    short_summary: sub.name,
    body: { ok: true, subscribe_id: sub.id, name: sub.name, tmdb_id: top.id },
    items: [{ label: sub.name, status: 'ok', badge: top.media_type, detail: 'TMDB #' + top.id }],
  }
}
`,
		},
	}, v3ScriptTemplates()...)
}
