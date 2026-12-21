export interface PageHeaderMeta {
  title: string
  subtitle: string
}

export interface SubNavLink {
  title: string
  to: string
  icon: string
}

const PAGE_META_MAP: Array<{ prefix: string } & PageHeaderMeta> = [
  { prefix: '/dashboard', title: '运行总览', subtitle: '订阅追更、多网盘入库与 302 播放链路实时状态' },
  { prefix: '/recommend', title: '探索发现', subtitle: '热门榜单与即时资源检索' },
  { prefix: '/discover', title: '探索发现', subtitle: '按类型、年份与流派筛选影片' },
  { prefix: '/resource', title: '探索发现', subtitle: '聚合站点资源检索结果' },
  { prefix: '/subscribe', title: '订阅管理', subtitle: '自动追更规则、洗版优先级与集数进度' },
  { prefix: '/calendar', title: '订阅管理', subtitle: '剧集更新时间线与排期日程' },
  { prefix: '/downloading', title: '下载管理', subtitle: 'qBittorrent 实时传输队列与做种监控' },
  { prefix: '/history', title: '媒体整理', subtitle: '硬链接归档、重命名与 Emby 刷新记录' },
  { prefix: '/filemanager', title: '文件管理', subtitle: '本地储存目录与媒体文件刮削清理' },
  { prefix: '/strm', title: 'STRM 管理', subtitle: '多网盘直连、增量 STRM 生成与 302 播放链路' },
  { prefix: '/toolbox', title: '工具箱', subtitle: '原生内置自动化扩展、保种维护与定时引擎控制' },
  { prefix: '/site', title: '站点管理', subtitle: '索引器站点、Cookie 状态与签到统计' },
  { prefix: '/setting', title: '系统设定', subtitle: '媒体目录、过滤优先级、Emby 与通知策略' },
]

export function resolvePageHeaderMeta(
  path: string,
  routeTitle?: unknown,
  options?: { enableStrm?: boolean },
): PageHeaderMeta {
  const normalized = path || '/dashboard'
  const match = PAGE_META_MAP.find(item => normalized === item.prefix || normalized.startsWith(`${item.prefix}/`))
  if (match) {
    if (match.prefix === '/dashboard' && options?.enableStrm === false) {
      return { title: match.title, subtitle: '订阅追更、下载整理与媒体库实时状态' }
    }
    return { title: match.title, subtitle: match.subtitle }
  }
  return {
    title: String(routeTitle || 'YOMUSE'),
    subtitle: '私人云端影音编排控制台',
  }
}

export function resolveHubSubLinks(path: string): SubNavLink[] {
  if (path === '/recommend' || path === '/discover' || path === '/resource') {
    return [
      { title: '推荐榜单', to: '/recommend', icon: 'mdi-star-outline' },
      { title: '条件探索', to: '/discover', icon: 'mdi-compass-outline' },
      { title: '搜索结果', to: '/resource', icon: 'mdi-magnify' },
    ]
  }
  if (path === '/subscribe/tv' || path === '/subscribe/movie' || path === '/calendar') {
    return [
      { title: '电视剧', to: '/subscribe/tv', icon: 'mdi-television' },
      { title: '电影', to: '/subscribe/movie', icon: 'mdi-movie-open-outline' },
      { title: '追剧日历', to: '/calendar', icon: 'mdi-calendar' },
    ]
  }
  return []
}
