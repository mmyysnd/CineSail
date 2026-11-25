import { describe, expect, it } from 'vitest'
import { imageSet, sized, wideImage } from '@/utils/image'

const POSTER = '/api/images/items/8/poster?v=3'

describe('image', () => {
  it('asks the image endpoint for a width and leaves other addresses alone', () => {
    expect(sized(POSTER, 320)).toBe('/api/images/items/8/poster?v=3&w=320')
    expect(sized('/api/images/items/8/poster', 320)).toBe('/api/images/items/8/poster?w=320')
    // 开发时的模拟图不是本站图片接口的地址，原样使用。
    expect(sized('/mock/poster.svg', 320)).toBe('/mock/poster.svg')
    expect(sized('data:image/svg+xml,abc', 320)).toBe('data:image/svg+xml,abc')
  })

  it('lists every width a position can use, and no wider', () => {
    expect(imageSet(POSTER, 480)).toBe(
      [
        '/api/images/items/8/poster?v=3&w=160 160w',
        '/api/images/items/8/poster?v=3&w=320 320w',
        '/api/images/items/8/poster?v=3&w=480 480w',
      ].join(', '),
    )
    // 上限不在档位上时取不超过它的那些档。
    expect(imageSet(POSTER, 500)).toBe(imageSet(POSTER, 480))
    expect(imageSet(POSTER, 1920)?.split(', ')).toHaveLength(6)
    expect(imageSet(POSTER, 1920)).toContain('w=1920 1920w')
    expect(imageSet('/mock/poster.svg', 1920)).toBeUndefined()
  })

  it('picks the picture for a 16:9 position by the type of the item', () => {
    const art = { thumb: '/t', backdrop: '/b' }
    // 普通视频和分集优先用缩略图。
    expect(wideImage({ type: 'video', art })).toBe('/t')
    expect(wideImage({ type: 'episode', art })).toBe('/t')
    expect(wideImage({ type: 'video', art: { backdrop: '/b' } })).toBe('/b')
    // 电影和剧集优先用背景图。
    expect(wideImage({ type: 'movie', art })).toBe('/b')
    expect(wideImage({ type: 'series', art })).toBe('/b')
    expect(wideImage({ type: 'movie', art: { thumb: '/t' } })).toBe('/t')
    expect(wideImage({ type: 'movie', art: { poster: '/p' } })).toBeUndefined()
  })
})
