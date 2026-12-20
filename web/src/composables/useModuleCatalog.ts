import { computed, ref } from 'vue'
import type { ModuleCatalogInfo } from '@/api/types'

export type ModuleCatalogType = 'downloader' | 'mediaserver' | 'notification' | string

/** 将宿主模块投影为配置表单可选项，不复制模块运行状态。 */
export interface ModuleOption {
  moduleId: string
  title: string
  value: string
}

/** YoMuse 内置支持的原生模块目录（剪枝 Python 动态模块发现接口）。 */
const YOMUSE_BUILTIN_MODULE_CATALOG: ModuleCatalogInfo[] = [
  { id: 'QbittorrentModule', name: 'qBittorrent', name_i18n: 'qBittorrent', name_key: 'downloader.qbittorrent', description_i18n: 'qBittorrent', description_key: 'downloader.qbittorrent', type: 'downloader', subtype: 'qbittorrent', option_value: 'qbittorrent', enabled: true, active: true },
  { id: 'EmbyModule', name: 'Emby', name_i18n: 'Emby', name_key: 'mediaserver.emby', description_i18n: 'Emby', description_key: 'mediaserver.emby', type: 'mediaserver', subtype: 'emby', option_value: 'emby', enabled: true, active: true },
  { id: 'TelegramModule', name: 'Telegram', name_i18n: 'Telegram', name_key: 'notification.telegram', description_i18n: 'Telegram', description_key: 'notification.telegram', type: 'notification', subtype: 'telegram', option_value: 'telegram', enabled: true, active: true },
  { id: 'WeChatModule', name: '企业微信', name_i18n: '企业微信', name_key: 'notification.wechat', description_i18n: '企业微信', description_key: 'notification.wechat', type: 'notification', subtype: 'wechat', option_value: 'wechat', enabled: true, active: true },
  { id: 'WebHookModule', name: 'Webhook', name_i18n: 'Webhook', name_key: 'notification.webhook', description_i18n: 'Webhook', description_key: 'notification.webhook', type: 'notification', subtype: 'webhook', option_value: 'webhook', enabled: true, active: true },
]

const moduleCatalog = ref<ModuleCatalogInfo[]>([...YOMUSE_BUILTIN_MODULE_CATALOG])
const moduleCatalogLoaded = ref(true)

/** 返回内置模块目录，不再请求已剪枝的 system/module-catalog 接口。 */
export function loadModuleCatalog(force = false): Promise<void> {
  void force
  moduleCatalog.value = [...YOMUSE_BUILTIN_MODULE_CATALOG]
  moduleCatalogLoaded.value = true
  return Promise.resolve()
}

/** 刷新内置模块目录。 */
export function refreshModuleCatalog(): Promise<void> {
  return loadModuleCatalog(true)
}

/** 判断后端目录是否登记了指定的服务类型，包含当前已关闭的类型。 */
export function isRegisteredModuleOption(type: ModuleCatalogType, value: string): boolean {
  return moduleCatalog.value.some(item => item.type === type && item.option_value === value)
}

/** 返回当前模块目录，供非表单入口判断模块是否仍然可用。 */
export function getModuleCatalog() {
  return moduleCatalog
}

/** 判断模块目录是否已成功加载。 */
export function isModuleCatalogLoaded() {
  return moduleCatalogLoaded
}

/** 判断指定宿主模块当前是否处于可运行状态。 */
export function isModuleActive(moduleId: string): boolean {
  return moduleCatalog.value.some(item => item.id === moduleId && item.active)
}

/** 提供内置模块目录及按模块类别构造的选择器选项。 */
export function useModuleCatalog() {
  const moduleOptions = (type: ModuleCatalogType) =>
    computed<ModuleOption[]>(() =>
      moduleCatalog.value
        .filter(item => item.type === type && item.option_value && item.enabled)
        .map(item => ({
          moduleId: item.id,
          title: item.name_i18n || item.name,
          value: item.option_value as string,
        })),
    )

  return {
    catalog: moduleCatalog,
    moduleOptions,
    isRegisteredModuleOption,
    loadModuleCatalog,
    refreshModuleCatalog,
  }
}
