import { describe, expect, it } from 'vitest'
import { findByText, moveActive, placeMenu } from '@/components/base/select'

const viewport = { width: 1280, height: 800 }

describe('placeMenu', () => {
  it('默认贴着输入框向下展开，左边对齐', () => {
    const place = placeMenu({ left: 300, top: 200, bottom: 246 }, { width: 205, height: 124 }, viewport)
    expect(place).toEqual({ left: 300, top: 256, maxHeight: 320, up: false })
  })

  it('下面放不下而上面更宽敞时向上展开', () => {
    const place = placeMenu({ left: 794, top: 565, bottom: 611 }, { width: 202, height: 237 }, viewport)
    expect(place.up).toBe(true)
    expect(place.top).toBeUndefined()
    // 浮层底边在输入框顶边之上 10px。
    expect(place.bottom).toBe(800 - 565 + 10)
    expect(place.maxHeight).toBe(320)
  })

  it('下面放得下就不向上翻，哪怕上面更宽敞', () => {
    const place = placeMenu({ left: 20, top: 500, bottom: 546 }, { width: 200, height: 124 }, viewport)
    expect(place.up).toBe(false)
    expect(place.top).toBe(556)
  })

  it('上下都放不下时用更宽敞的一边，多出来的在浮层里滚动', () => {
    const small = { width: 390, height: 300 }
    const below = placeMenu({ left: 16, top: 40, bottom: 86 }, { width: 300, height: 500 }, small)
    expect(below.up).toBe(false)
    expect(below.maxHeight).toBe(300 - 86 - 10 - 12)
    const above = placeMenu({ left: 16, top: 220, bottom: 266 }, { width: 300, height: 500 }, small)
    expect(above.up).toBe(true)
    expect(above.maxHeight).toBe(220 - 10 - 12)
  })

  it('窗口再矮也留出最小高度', () => {
    const place = placeMenu(
      { left: 16, top: 40, bottom: 86 },
      { width: 300, height: 500 },
      { width: 390, height: 120 },
    )
    expect(place.maxHeight).toBe(96)
  })

  it('不伸出窗口的左右两边', () => {
    const right = placeMenu({ left: 1150, top: 100, bottom: 146 }, { width: 240, height: 100 }, viewport)
    expect(right.left).toBe(1280 - 12 - 240)
    const left = placeMenu({ left: 2, top: 100, bottom: 146 }, { width: 240, height: 100 }, viewport)
    expect(left.left).toBe(12)
  })
})

describe('moveActive', () => {
  it('方向键一次移动一项，到头就停住', () => {
    expect(moveActive('ArrowDown', 0, 3)).toBe(1)
    expect(moveActive('ArrowDown', 2, 3)).toBe(2)
    expect(moveActive('ArrowUp', 1, 3)).toBe(0)
    expect(moveActive('ArrowUp', 0, 3)).toBe(0)
  })

  it('还没指着哪一项时，向下到第一项、向上到最后一项', () => {
    expect(moveActive('ArrowDown', -1, 3)).toBe(0)
    expect(moveActive('ArrowUp', -1, 3)).toBe(2)
  })

  it('Home 与 End 到两端', () => {
    expect(moveActive('Home', 2, 5)).toBe(0)
    expect(moveActive('End', 1, 5)).toBe(4)
  })

  it('翻页键一次移动八项，不越过两端', () => {
    expect(moveActive('PageDown', 1, 20)).toBe(9)
    expect(moveActive('PageDown', 15, 20)).toBe(19)
    expect(moveActive('PageUp', 10, 20)).toBe(2)
    expect(moveActive('PageUp', 3, 20)).toBe(0)
  })

  it('别的键不动；没有选项时不指着任何一项', () => {
    expect(moveActive('a', 1, 3)).toBe(1)
    expect(moveActive('ArrowDown', 0, 0)).toBe(-1)
  })
})

describe('findByText', () => {
  const labels = ['Automatic', 'VAAPI', 'NVENC', 'Quick Sync', 'VideoToolbox', 'Software only']

  it('按开头找，不分大小写', () => {
    expect(findByText(labels, 'n', 0)).toBe(2)
    expect(findByText(labels, 'Q', 0)).toBe(3)
    expect(findByText(labels, 'vi', 0)).toBe(4)
  })

  it('反复按同一个字，在这个字开头的几项之间轮换', () => {
    expect(findByText(labels, 'v', 0)).toBe(1)
    expect(findByText(labels, 'vv', 1)).toBe(4)
    expect(findByText(labels, 'vvv', 4)).toBe(1)
  })

  it('连着键入几个不同的字时从指着的那一项找起', () => {
    expect(findByText(labels, 'va', 1)).toBe(1)
    expect(findByText(labels, 'so', 2)).toBe(5)
  })

  it('中文选项同样按开头找', () => {
    const options = ['30 天', '7 天', '关闭浏览器即失效', '自定义']
    expect(findByText(options, '自', 0)).toBe(3)
    expect(findByText(options, '7', 0)).toBe(1)
  })

  it('找不到返回 -1', () => {
    expect(findByText(labels, 'z', 0)).toBe(-1)
    expect(findByText(labels, '', 0)).toBe(-1)
    expect(findByText([], 'a', -1)).toBe(-1)
  })
})
