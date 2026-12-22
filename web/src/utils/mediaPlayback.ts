import type { FileItem, MediaInfo } from '@/api/types'
import { nativeChromeActive } from '@/native/layout'
import { getProxyImageUrl } from '@/utils/imageUtils'

const localMediaExtensions = new Set([
  '.3gp',
  '.asf',
  '.avi',
  '.divx',
  '.flv',
  '.m2ts',
  '.m4v',
  '.mkv',
  '.mov',
  '.mp4',
  '.mpeg',
  '.mpg',
  '.mts',
  '.mxf',
  '.ogv',
  '.strm',
  '.ts',
  '.vob',
  '.webm',
  '.wmv',
])

const localAudioExtensions = new Set([
  '.ac3',
  '.aac',
  '.amr',
  '.aif',
  '.aifc',
  '.aiff',
  '.alac',
  '.ape',
  '.caf',
  '.dff',
  '.dsf',
  '.flac',
  '.m4a',
  '.m4b',
  '.m4p',
  '.mka',
  '.mid',
  '.midi',
  '.mp3',
  '.mpc',
  '.oga',
  '.ogg',
  '.opus',
  '.tak',
  '.tta',
  '.wav',
  '.wma',
  '.wv',
  '.pcm',
])

/** 决定原生播放器呈现视频控制层或音乐歌词界面。 */
export type PlaybackMediaType = 'video' | 'audio'

/** 判断当前 App 是否已完成原生播放器能力协商。 */
export function canUseNativeMediaPlayback(): boolean {
  return typeof window !== 'undefined' && nativeChromeActive.value && window.MoviePilotNative?.playbackVersion === 1
}

/** 为原生播放器生成当前实例图片代理地址，不直接向外站暴露原始封面地址。 */
export function getNativePlaybackArtworkURL(imageURL?: string, useCookies = false): string | undefined {
  if (!imageURL || !/^https?:\/\//i.test(imageURL)) return undefined
  try {
    const proxied = getProxyImageUrl(imageURL, { useCookies, maxWidth: 720, quality: 88 })
    const url = new URL(proxied, document.baseURI)
    return url.origin === window.location.origin ? url.href : undefined
  } catch {
    return undefined
  }
}

/** 检查文件管理条目是否为本地支持的视频、音频或 STRM 文件。 */
export function isLocalPlayableMediaFile(item: Partial<Pick<FileItem, 'storage' | 'type' | 'path'>>): boolean {
  if (item.storage !== 'local' || item.type !== 'file' || !item.path) return false
  const filename = item.path.split(/[\\/]/).at(-1) || ''
  const extension = filename.slice(filename.lastIndexOf('.')).toLowerCase()
  return localMediaExtensions.has(extension) || localAudioExtensions.has(extension)
}

/** 按文件名扩展名识别音频；STRM 类型可由调用方的音乐业务上下文指定。 */
export function getLocalPlaybackMediaType(file: Pick<FileItem, 'name' | 'path'>): PlaybackMediaType {
  const filename = file.path?.split(/[\\/]/).at(-1) || file.name || ''
  const extension = filename.slice(filename.lastIndexOf('.')).toLowerCase()
  return localAudioExtensions.has(extension) ? 'audio' : 'video'
}

/** 将媒体库搜索命中的单集或单曲按服务器来源送入 App 原生播放器。 */
export function playMediaServerLibraryItem(
  itemId: string,
  title: string,
  server?: string,
  artworkURL?: string,
  queue?: Array<{ itemId: string; title: string; server?: string; artworkURL?: string }>,
): boolean {
  if (!canUseNativeMediaPlayback() || !itemId || !title) return false
  window.dispatchEvent(
    new CustomEvent('moviepilot:playback-open', {
      detail: {
        itemId,
        title,
        ...(server ? { server } : {}),
        ...(artworkURL ? { artworkURL } : {}),
        ...(queue && queue.length > 1
          ? { queue, queueIndex: queue.findIndex(item => item.itemId === itemId && item.server === server) }
          : {}),
      },
    }),
  )
  return true
}

/** YoMuse 为纯 Web 端 + Emby/STRM 302 播放，不提供原生 App 单文件流票据。 */
export async function playLocalMediaFile(
  file: FileItem,
  title: string,
  mediaType: PlaybackMediaType = 'video',
): Promise<boolean> {
  void file
  void title
  void mediaType
  return false
}

/** YoMuse 不包含音乐播放模块。 */
export async function playMusicTrack(
  music: {
    media_source?: string
    media_id?: string
    music_type?: string
    title?: string
    artists?: string[]
    artist?: string
    album?: string
    album_artist?: string
    cover_url?: string
    poster_path?: string
    year?: number | string
    track_number?: number
    disc_number?: number
  },
  playlist?: MediaInfo[],
): Promise<boolean> {
  void music
  void playlist
  return false
}
