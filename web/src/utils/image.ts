import type { ItemCard } from '@/api/types'

/** 图片接口的宽度档位，与服务端一致（见 docs/05-api.md 第 8 节）。 */
const WIDTHS = [160, 320, 480, 780, 1280, 1920] as const

/** 只有本站图片接口的地址才能按宽度取图；其他地址（开发时的模拟图）原样使用。 */
function resizable(url: string): boolean {
  return url.startsWith('/api/images/')
}

/** 取某个宽度档位的图片地址。 */
export function sized(url: string, width: number): string {
  if (!resizable(url)) return url
  return `${url}${url.includes('?') ? '&' : '?'}w=${width}`
}

/** 供 srcset 使用的一组地址；max 是这个位置用得到的最大宽度。 */
export function imageSet(url: string, max: number): string | undefined {
  if (!resizable(url)) return undefined
  return WIDTHS.filter((w) => w <= max)
    .map((w) => `${sized(url, w)} ${w}w`)
    .join(', ')
}

/**
 * 各个位置的图片在页面上占多宽（img 的 sizes 写法），与样式里的尺寸一一对应。
 * 浏览器拿它和屏幕的像素密度一起，从各档宽度里挑最合适的一张。
 */
export const SIZES = {
  /** 横向片单里的海报：.scroller 的 --pw。 */
  posterRow: '(max-width: 820px) 31vw, clamp(124px, 12.4vw, 196px)',
  /** 横向片单里的宽卡：.scroller.wide 的 --pw。 */
  wideRow: '(max-width: 820px) 68vw, clamp(236px, 23vw, 356px)',
  /** 海报网格：列宽在最小值与两倍之间，取常见情况。 */
  posterGrid: '(max-width: 820px) 31vw, clamp(132px, 15vw, 250px)',
  /** 宽卡网格；手机上一行一张。 */
  wideGrid: '(max-width: 820px) 92vw, clamp(240px, 30vw, 460px)',
  /** 详情页的海报。 */
  detailPoster: '(max-width: 820px) min(46vw, 220px), clamp(180px, 19vw, 280px)',
  /** 详情页没有海报时放在同一位置的宽图。 */
  detailWide: '(max-width: 820px) min(78vw, 360px), clamp(260px, 30vw, 440px)',
  /** 分集缩略图。 */
  episode: '200px',
} as const

/** 16:9 的位置用哪张图：普通视频和分集优先用缩略图，电影和剧集优先用背景图。 */
export function wideImage(item: Pick<ItemCard, 'type' | 'art'>): string | undefined {
  const { thumb, backdrop } = item.art
  return item.type === 'video' || item.type === 'episode' ? (thumb ?? backdrop) : (backdrop ?? thumb)
}
