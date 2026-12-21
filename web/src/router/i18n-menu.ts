import type { NavMenu, NavMenuTabItem } from '@/@layouts/types'
import type { Composer } from 'vue-i18n'
import { PERMISSION_FEATURE } from '@/utils/permission'
import { getMediaSourceCatalog, isMediaSourceCatalogLoaded } from '@/utils/mediaId'

/**
 * YoMuse 3 组 10 项紧凑主导航菜单：
 * - 顶部：仪表盘
 * - 影视与订阅（discovery）：探索发现（推荐/探索/搜索结果）、订阅管理（电视剧/电影/追剧日历）
 * - 整理与网盘（organize）：下载管理、媒体整理、文件管理、STRM 管理
 * - 系统（system）：工具箱、站点管理、设定
 */
export function getNavMenus(t: Composer['t'], options?: { enableStrm?: boolean }): NavMenu[] {
  const enableStrm = options?.enableStrm ?? true
  const menus: NavMenu[] = [
    {
      title: t('navItems.dashboard'),
      icon: 'mdi-home-outline',
      iconColor: 'primary',
      to: '/dashboard',
      header: t('menu.start'),
      admin: false,
      footer: true,
      permission: 'admin',
    },
    {
      title: '探索发现',
      full_title: '探索发现',
      icon: 'mdi-compass-outline',
      iconColor: 'info',
      to: '/recommend',
      matchPrefixes: ['/recommend', '/discover', '/resource'],
      header: t('menu.discovery'),
      admin: false,
      footer: true,
      permission: 'discovery',
      feature: PERMISSION_FEATURE.DISCOVERY_RECOMMEND,
      tabs: getRecommendTabs(t),
    },
    {
      title: '订阅管理',
      full_title: '订阅管理',
      icon: 'mdi-television',
      iconColor: 'warning',
      to: '/subscribe/tv',
      matchPrefixes: ['/subscribe', '/calendar'],
      header: t('menu.discovery'),
      admin: false,
      footer: true,
      permission: 'subscribe',
      feature: PERMISSION_FEATURE.SUBSCRIBE_TV,
      tabs: getSubscribeTvTabs(t),
    },
    {
      title: t('navItems.downloadManager'),
      icon: 'mdi-download-outline',
      iconColor: 'info',
      to: '/downloading',
      header: t('menu.organize'),
      admin: false,
      permission: 'manage',
      feature: PERMISSION_FEATURE.MANAGE_DOWNLOADING,
    },
    {
      title: t('navItems.mediaOrganize'),
      icon: 'mdi-folder-play-outline',
      iconColor: 'warning',
      to: '/history',
      header: t('menu.organize'),
      admin: true,
      permission: 'manage',
      feature: PERMISSION_FEATURE.MANAGE_HISTORY,
    },
    {
      title: t('navItems.fileManager'),
      icon: 'mdi-folder-multiple-outline',
      iconColor: 'success',
      to: '/filemanager',
      header: t('menu.organize'),
      admin: true,
      permission: 'manage',
      feature: PERMISSION_FEATURE.MANAGE_FILEMANAGER,
    },
    {
      title: 'STRM 管理',
      full_title: 'STRM 管理',
      icon: 'mdi-cloud-outline',
      iconColor: 'primary',
      to: '/strm',
      header: t('menu.organize'),
      admin: true,
      footer: true,
      permission: 'manage',
    },
    {
      title: '工具箱',
      full_title: '工具箱',
      icon: 'mdi-toolbox-outline',
      iconColor: 'primary',
      to: '/toolbox',
      header: t('menu.system'),
      admin: true,
      permission: 'admin',
    },
    {
      title: t('navItems.siteManager'),
      icon: 'mdi-web',
      iconColor: 'info',
      to: '/site',
      header: t('menu.system'),
      admin: true,
      permission: 'manage',
      feature: PERMISSION_FEATURE.MANAGE_SITE,
    },
    {
      title: t('navItems.settings'),
      icon: 'mdi-cog-outline',
      iconColor: 'secondary',
      to: '/setting',
      header: t('menu.system'),
      admin: true,
      permission: 'admin',
      tabs: getSettingTabs(t),
    },
  ]
  return enableStrm ? menus : menus.filter(item => item.to !== '/strm')
}

export function getRecommendTabs(t: Composer['t']): NavMenuTabItem[] {
  return [
    { title: t('recommend.all'), icon: 'mdi-filmstrip-box-multiple', tab: t('recommend.all') },
    { title: t('recommend.categoryMovie'), icon: 'mdi-movie', tab: t('recommend.categoryMovie') },
    { title: t('recommend.categoryTV'), icon: 'mdi-television-classic', tab: t('recommend.categoryTV') },
    { title: t('recommend.categoryAnime'), icon: 'mdi-animation', tab: t('recommend.categoryAnime') },
    { title: t('recommend.categoryRankings'), icon: 'mdi-trophy', tab: t('recommend.categoryRankings') },
  ]
}

export function getSettingTabs(t: Composer['t']): NavMenuTabItem[] {
  return [
    { title: t('settingTabs.system.title'), icon: 'mdi-server-network', tab: 'system', description: t('settingTabs.system.description') },
    { title: t('settingTabs.directory.title'), icon: 'mdi-folder', tab: 'directory', description: t('settingTabs.directory.description') },
    { title: t('settingTabs.site.title'), icon: 'mdi-web', tab: 'site', description: t('settingTabs.site.description') },
    { title: t('settingTabs.rule.title'), icon: 'mdi-filter', tab: 'rule', description: t('settingTabs.rule.description') },
    { title: t('settingTabs.search.title'), icon: 'mdi-magnify', tab: 'search', description: t('settingTabs.search.description') },
    { title: t('settingTabs.subscribe.title'), icon: 'mdi-rss', tab: 'subscribe', description: t('settingTabs.subscribe.description') },
    { title: t('settingTabs.messaging.title'), icon: 'mdi-bell', tab: 'messaging', description: t('settingTabs.messaging.description') },
    { title: '数据迁移', icon: 'mdi-database-import-outline', tab: 'migrate', description: '无损导入 MoviePilot v3 / YoLink / Muvyo 数据与 STRM' },
  ]
}

export function getSubscribeMovieTabs(t: Composer['t']): NavMenuTabItem[] {
  return [
    { title: t('subscribeTabs.movie.mysub'), tab: 'mysub', icon: 'mdi-bell-check' },
    { title: t('subscribeTabs.movie.popular'), tab: 'popular', icon: 'mdi-fire' },
  ]
}

export function getSubscribeTvTabs(t: Composer['t']): NavMenuTabItem[] {
  return [
    { title: t('subscribeTabs.tv.mysub'), tab: 'mysub', icon: 'mdi-bell-check' },
    { title: t('subscribeTabs.tv.popular'), tab: 'popular', icon: 'mdi-fire' },
  ]
}

export function getDiscoverTabs(): NavMenuTabItem[] {
  const sourceCatalog = getMediaSourceCatalog()
  if (!isMediaSourceCatalogLoaded().value) return []

  const discoverViewSources = new Set(['themoviedb', 'douban', 'bangumi', 'anilist'])
  const iconBySource: Record<string, string> = {
    themoviedb: 'mdi-movie-search-outline',
    douban: 'mdi-book-open-page-variant-outline',
    bangumi: 'mdi-calendar-star-outline',
    anilist: 'mdi-alpha-a-circle-outline',
  }

  return sourceCatalog.value
    .filter(source => discoverViewSources.has(source.media_source))
    .map(source => ({
      title: source.name,
      tab: source.media_source,
      icon: iconBySource[source.media_source] ?? 'mdi-database-search-outline',
    }))
}

export type PluginSidebarSection = 'start' | 'discovery' | 'subscribe' | 'organize' | 'system'

export function pluginSidebarSectionToHeaderKey(section: string, t: Composer['t']): string {
  const map: Record<string, string> = {
    start: 'menu.start',
    discovery: 'menu.discovery',
    subscribe: 'menu.subscribe',
    organize: 'menu.organize',
    system: 'menu.system',
  }
  return t(map[section] ?? 'menu.system')
}
