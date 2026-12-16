/** YoMuse 仅保留影视（电影/电视剧）核心能力，音乐模块已彻底剪枝。 */
export function isMusicEnabled(): boolean {
  return false
}

/** 关闭音乐时仅过滤音乐媒体类型，未知类型及影视选项保持可用。 */
export function isMediaTypeEnabled(value: unknown): boolean {
  return isMusicEnabled() || !['音乐', 'music'].includes(String(value ?? '').toLowerCase())
}

/** 过滤字符串或带 value/label 字段的媒体类型选项，保留原始配置对象。 */
export function filterMusicOptions<T>(items: readonly T[]): T[] {
  return items.filter(item => {
    const value = item && typeof item === 'object' ? (item as { value?: unknown; label?: unknown }) : null
    return isMediaTypeEnabled(value ? (value.value ?? value.label) : item)
  })
}

/** 覆盖音乐详情、订阅、榜单和资源搜索的直接 URL 访问。 */
export function isMusicRoute(path: string, query: Record<string, unknown> = {}): boolean {
  return (
    /^\/(music(?:\/|$)|subscribe\/music(?:\/|$)|browse\/recommend\/music_)/.test(path) ||
    [query.type, query.media_type, query.source, query.tab].some(value =>
      ['music', '音乐', 'musicbrainz', 'doubanmusic', 'theaudiodb'].includes(String(value ?? '').toLowerCase()),
    )
  )
}
