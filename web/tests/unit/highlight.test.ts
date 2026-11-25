import { describe, expect, it } from 'vitest'
import { highlight } from '@/utils/highlight'

/** 把分段结果写成一行，命中的部分用方括号括起来，方便比对。 */
function marked(text: string, query: string): string {
  return highlight(text, query)
    .map((s) => (s.hit ? `[${s.text}]` : s.text))
    .join('')
}

describe('highlight', () => {
  it('标出连续出现的第一处，不分大小写', () => {
    expect(marked('The Wandering Earth', 'wander')).toBe('The [Wander]ing Earth')
    expect(marked('Alpha and alpha', 'ALPHA')).toBe('[Alpha] and alpha')
    expect(marked('流浪地球', '地球')).toBe('流浪[地球]')
  })

  it('全角半角、重音符号与特殊字母按同一个字比较', () => {
    expect(marked('Amélie', 'amelie')).toBe('[Amélie]')
    expect(marked('ＡＢＣ 物语', 'abc')).toBe('[ＡＢＣ] 物语')
    expect(marked('Straße 7', 'strasse')).toBe('[Straße] 7')
    expect(marked('Alpha', 'ａｌ')).toBe('[Al]pha')
  })

  it('忽略搜索词和标题里的空白与标点', () => {
    expect(marked('Spider-Man: Homecoming', 'spiderman')).toBe('[Spider-Man]: Homecoming')
    expect(marked('流浪地球', ' 流浪 地球 ')).toBe('[流浪地球]')
    expect(marked('WALL·E', 'wall e')).toBe('[WALL·E]')
  })

  it('没有连续出现、但每个字按顺序都在时逐字标出', () => {
    expect(marked('Charlie', 'cle')).toBe('[C]har[l]i[e]')
    expect(marked('流浪地球', '流球')).toBe('[流]浪地[球]')
    // 相邻的命中并成一段。
    expect(marked('Interstellar', 'intstel')).toBe('[Int]er[stel]lar')
  })

  it('对不上时整段不标', () => {
    expect(marked('Bravo', 'barvo')).toBe('Bravo')
    expect(marked('Alpha', 'zzz')).toBe('Alpha')
    expect(highlight('Alpha', 'zzz')).toEqual([{ text: 'Alpha', hit: false }])
  })

  it('空的搜索词或只有标点时不标；空文字没有分段', () => {
    expect(marked('Alpha', '')).toBe('Alpha')
    expect(marked('Alpha', ' …！')).toBe('Alpha')
    expect(highlight('', 'a')).toEqual([])
  })

  it('不拆开表情和生僻字', () => {
    expect(marked('𠮷野家の朝', '野家')).toBe('𠮷[野家]の朝')
    expect(marked('Up 🎈 High', 'uphigh')).toBe('[Up 🎈 High]')
  })

  it('分段拼起来还是原来的文字', () => {
    for (const [text, query] of [
      ['Spider-Man: Homecoming', 'man home'],
      ['Amélie Poulain', 'ame pou'],
      ['北纬三十度', '北度'],
    ] as const) {
      expect(
        highlight(text, query)
          .map((s) => s.text)
          .join(''),
      ).toBe(text)
    }
  })
})
