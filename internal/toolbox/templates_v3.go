package toolbox

func v3ScriptTemplates() []ScriptTemplate {
	return []ScriptTemplate{
		{
			ID:          "emby_speed_limiter",
			Name:        "Emby 播放自动限速（QB+TR）",
			Category:    "下载与做种",
			Trigger:     "事件",
			Builtin:     true,
			Description: "监听 Emby 播放开始/停止 Webhook，自动对 qBittorrent 与 Transmission 做种任务限速与恢复。",
			Code: `// ==YoMuseScript==
// @version 1.0.0
// @author YOMUSE
// @category 下载控制
// ==/YoMuseScript==

exports.meta = {
  id: 'emby_speed_limiter',
  name: 'Emby 播放自动限速',
  meta: 'QB + TR 双持 · 脚本扩展',
  description: '监听 Emby 播放事件，观影时自动限制下载器上传带宽，停止播放后自动恢复不限速。',
  icon: 'mdi-speedometer-slow',
  tone: 'amber',
  version: '1.0.0',
  author: 'YOMUSE',
  category: '下载控制',
  events: ['emby.webhook'],
  permissions: ['qb.write', 'tr.write'],
  timeout_sec: 30,
}

exports.schema = [
  { key: 'up_limit_kbps', label: '播放时上传限速 (KB/s)', type: 'number', default: 1024 },
  { key: 'apply_qb', label: '作用于 qBittorrent', type: 'switch', default: true },
  { key: 'apply_tr', label: '作用于 Transmission', type: 'switch', default: true },
]

exports.onEvent = function (ev, ctx) {
  const name = String(ev.emby_event || '').toLowerCase()
  const isStart = name.indexOf('playback.start') >= 0
  const isStop = name.indexOf('playback.stop') >= 0
  if (!isStart && !isStop) {
    return { summary: '忽略非播放事件：' + name, level: 'info' }
  }
  const limitBytes = isStart ? Math.max(64, Number(ctx.config.up_limit_kbps || 1024)) * 1024 : 0
  let touched = 0
  if (ctx.config.apply_qb) {
    const qbs = ctx.qb.listTorrents().map(function (t) { return t.hash })
    if (qbs.length > 0) {
      ctx.qb.setLimit(qbs, -1, limitBytes)
      touched += qbs.length
    }
  }
  if (ctx.config.apply_tr) {
    const trs = ctx.tr.listTorrents().map(function (t) { return t.hash })
    if (trs.length > 0) {
      ctx.tr.setLimit(trs, -1, limitBytes)
      touched += trs.length
    }
  }
  const label = isStart ? '已开启播放限速' : '已恢复不限速'
  return { summary: label + '（影响 ' + touched + ' 个任务）', short_summary: label }
}
`,
		},
		{
			ID:          "episode_tagger",
			Name:        "剧集集数自动打标（QB+TR）",
			Category:    "下载与做种",
			Trigger:     "定时 + 事件",
			Builtin:     true,
			Description: "扫描 qBittorrent 与 Transmission 剧集种子，自动提取 E01 / E01-06 集数标签写回下载器。",
			Code: `// ==YoMuseScript==
// @version 1.0.0
// @author YOMUSE
// @category 下载管理
// ==/YoMuseScript==

exports.meta = {
  id: 'episode_tagger',
  name: '剧集集数自动打标',
  meta: 'QB + TR 通用 · 脚本扩展',
  description: '自动识别剧集种子名称中的 S01E05 / E01-E06 集数并添加标签，支持手动或定时巡检。',
  icon: 'mdi-tag-text-outline',
  tone: 'sky',
  version: '1.0.0',
  author: 'YOMUSE',
  category: '下载管理',
  schedule: '*/30 * * * *',
  events: ['download.added'],
  permissions: ['qb.write', 'tr.write'],
  timeout_sec: 30,
}

exports.schema = [
  { key: 'prefix', label: '标签前缀（可留空）', type: 'text', default: '' },
  { key: 'enable_tr', label: '同时处理 Transmission', type: 'switch', default: true },
]

function extractEpTag(name, prefix) {
  const m = String(name || '').match(/S\d{1,2}E(\d{1,3})(?:-E?(\d{1,3}))?/i)
  if (!m) return ''
  const tag = m[2] ? ('E' + m[1] + '-' + m[2]) : ('E' + m[1])
  return String(prefix || '') + tag
}

exports.run = function (ctx) {
  const prefix = String(ctx.config.prefix || '')
  const items = []
  let tagged = 0
  ctx.qb.listTorrents().forEach(function (t) {
    const tag = extractEpTag(t.name, prefix)
    if (tag && String(t.tags || '').indexOf(tag) < 0) {
      ctx.qb.addTags([t.hash], [tag])
      tagged++
      items.push({ label: t.name, status: 'ok', badge: 'QB · ' + tag, detail: '已补打集数标签' })
    }
  })
  if (ctx.config.enable_tr) {
    ctx.tr.listTorrents().forEach(function (t) {
      const tag = extractEpTag(t.name, prefix)
      const cur = Array.isArray(t.labels) ? t.labels : []
      if (tag && cur.indexOf(tag) < 0) {
        ctx.tr.setLabels([t.hash], cur.concat([tag]))
        tagged++
        items.push({ label: t.name, status: 'ok', badge: 'TR · ' + tag, detail: '已补打集数标签' })
      }
    })
  }
  return { summary: '集数打标完成：新增 ' + tagged + ' 条', short_summary: '新增 ' + tagged + ' 条', items: items }
}

exports.onEvent = function (_ev, ctx) {
  return exports.run(ctx)
}
`,
		},
		{
			ID:          "cross_seed_panel",
			Name:        "做种与辅种总览面板",
			Category:    "声明式面板",
			Trigger:     "面板",
			Builtin:     true,
			Description: "展示 exports.view + exports.onAction 声明式工作台协议，汇总 QB/TR 做种状态并支持面板内一键动作。",
			Code: `// ==YoMuseScript==
// @version 1.0.0
// @author YOMUSE
// @category 声明式工作台
// ==/YoMuseScript==

exports.meta = {
  id: 'cross_seed_panel',
  name: '做种与辅种总览面板',
  meta: '声明式 UI 示例 · 脚本扩展',
  description: '演示如何通过 exports.view 与 exports.onAction 构建零 XSS 声明式统计面板，并可按需接入辅种接口。',
  icon: 'mdi-view-dashboard-outline',
  tone: 'emerald',
  version: '1.0.0',
  author: 'YOMUSE',
  category: '声明式工作台',
  permissions: ['downloader.add'],
  timeout_sec: 30,
}

exports.schema = [
  { key: 'default_downloader', label: '辅种目标下载器', type: 'select', default: 'qbittorrent', options: ['qbittorrent', 'transmission'] },
]

exports.view = function (ctx) {
  const qbs = ctx.qb.listTorrents()
  const trs = ctx.tr.listTorrents()
  const rows = []
  qbs.slice(0, 40).forEach(function (t) {
    rows.push({
      id: t.hash,
      cells: [t.name, 'qBittorrent', Number(t.ratio || 0).toFixed(2)],
      badge: { text: t.state || 'seeding', tone: t.ratio >= 1 ? 'success' : 'primary' },
    })
  })
  trs.slice(0, 40).forEach(function (t) {
    rows.push({
      id: t.hash,
      cells: [t.name, 'Transmission', Number(t.ratio || 0).toFixed(2)],
      badge: { text: 'TR', tone: t.ratio >= 1 ? 'success' : 'default' },
    })
  })
  return {
    title: 'QB + TR 做种与辅种面板',
    subtitle: '由 exports.view(ctx) 返回纯 JSON，YOMUSE 原生安全渲染（零 XSS）',
    notice: '点击下方动作按钮会触发 exports.onAction，也可扩展调用 ctx.qb.addTorrent / ctx.tr.addTorrent 推送辅种。',
    kpis: [
      { label: 'qB 任务数', value: qbs.length, tone: 'primary' },
      { label: 'TR 任务数', value: trs.length, tone: 'success' },
      { label: '累计核对次数', value: Number(ctx.kv.get('checks') || 0), tone: 'default' },
    ],
    table: {
      searchable: true,
      columns: ['种子名称', '下载器', '分享率'],
      rows: rows,
    },
    actions: [
      { id: 'record_check', label: '记录一次快照核对', tone: 'primary' },
      { id: 'reset_counter', label: '清零计数', tone: 'danger', confirm: '确认清零本地 KV 核对计数？' },
    ],
  }
}

exports.onAction = function (actionId, _payload, ctx) {
  if (actionId === 'record_check') {
    const next = Number(ctx.kv.get('checks') || 0) + 1
    ctx.kv.set('checks', next)
    return { summary: '已完成第 ' + next + ' 次快照核对' }
  }
  if (actionId === 'reset_counter') {
    ctx.kv.del('checks')
    return { summary: '已清零快照核对计数' }
  }
  return { summary: '未知动作：' + actionId, level: 'warning' }
}

exports.run = function (ctx) {
  return exports.onAction('record_check', null, ctx)
}
`,
		},
		{
			ID:          "invalid_seed_cleaner",
			Name:        "过期/失效种清理（可选 H&R 校验）",
			Category:    "下载与做种",
			Trigger:     "按需",
			Builtin:     true,
			HighRisk:    true,
			Description: "演示 downloader.delete 删种权限与可选 respectHR / isHRProtected 校验，默认仅删任务保留文件，支持 Dry-Run 试运行核对。",
			Code: `// ==YoMuseScript==
// @version 1.0.0
// @author YOMUSE
// @category 种子维护
// ==/YoMuseScript==

exports.meta = {
  id: 'invalid_seed_cleaner',
  name: '过期/失效种清理模板',
  meta: 'QB + TR 删种 · 可选 H&R 校验',
  description: '按指定标签筛选待清理种子并调用 ctx.qb.remove，支持可选开启 respectHR 避开 H&R/保种任务，支持 Dry-Run 先试跑。',
  icon: 'mdi-broom',
  tone: 'rose',
  version: '1.0.0',
  author: 'YOMUSE',
  category: '种子维护',
  permissions: ['downloader.delete'],
  timeout_sec: 30,
}

exports.schema = [
  { key: 'target_tag', label: '待清理标签（精确匹配）', type: 'text', default: '待清理' },
  { key: 'delete_files', label: '同时删除磁盘源文件', type: 'switch', default: false },
  { key: 'respect_hr', label: '跳过 H&R 与保种豁免标签', type: 'switch', default: true },
]

exports.run = function (ctx) {
  const tag = String(ctx.config.target_tag || '').trim().toLowerCase()
  if (!tag) {
    return { summary: '未配置待清理标签，已跳过', level: 'warning' }
  }
  const deleteFiles = Boolean(ctx.config.delete_files)
  const respectHR = ctx.config.respect_hr !== false
  const candidates = ctx.qb.listTorrents().filter(function (t) {
    return String(t.tags || '').split(',').some(function (x) {
      return x.trim().toLowerCase() === tag
    })
  })
  if (candidates.length === 0) {
    return { summary: '未发现命中标签「' + tag + '」的种子', level: 'info' }
  }
  const res = ctx.qb.remove(
    candidates.map(function (t) { return t.hash }),
    { deleteFiles: deleteFiles, respectHR: respectHR },
  )
  return {
    summary: '已删 ' + res.deleted.length + ' 条，跳过 H&R ' + res.skipped_hr.length + ' 条、豁免 ' + res.skipped_exempt.length + ' 条',
    short_summary: '删 ' + res.deleted.length + ' / 跳过 ' + (res.skipped_hr.length + res.skipped_exempt.length),
    items: candidates.map(function (t) {
      const status = res.deleted.indexOf(t.hash) >= 0 ? 'ok' : 'skip'
      const badge = res.skipped_hr.indexOf(t.hash) >= 0 ? 'H&R 保护' : (res.skipped_exempt.indexOf(t.hash) >= 0 ? '保种豁免' : (res.dry_run ? '试运行' : '已移除'))
      return { label: t.name, status: status, badge: badge, detail: t.hash.slice(0, 12) }
    }),
  }
}
`,
		},
	}
}
