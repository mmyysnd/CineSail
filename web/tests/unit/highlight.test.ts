import { describe, expect, it } from 'vitest'
import { type Mark, segments } from '@/utils/highlight'

/** 把分段结果写成一行，命中的部分用方括号括起来，方便比对。 */
function marked(text: string, marks?: Mark[]): string {
  return segments(text, marks)
    .map((s) => (s.hit ? `[${s.text}]` : s.text))
    .join('')
}

describe('segments', () => {
  it('照着给出的位置标出命中的部分', () => {
    expect(marked('潮汐信号', [[0, 2]])).toBe('[潮汐]信号')
    expect(marked('The Wandering Earth', [[4, 10]])).toBe('The [Wander]ing Earth')
    expect(marked('流浪地球', [[2, 4]])).toBe('流浪[地球]')
    expect(marked('潮汐', [[0, 2]])).toBe('[潮汐]')
  })

  it('可以有好几段', () => {
    expect(
      marked('流浪地球 2', [
        [0, 4],
        [5, 6],
      ]),
    ).toBe('[流浪地球] [2]')
    expect(
      marked('潮汐信号', [
        [0, 1],
        [2, 3],
      ]),
    ).toBe('[潮]汐[信]号')
  })

  it('没有命中的位置时整段不标', () => {
    expect(marked('Bravo', [])).toBe('Bravo')
    expect(marked('Bravo')).toBe('Bravo')
    expect(marked('')).toBe('')
  })

  it('位置越界、颠倒、重叠或顺序不对时不出错', () => {
    expect(marked('Alpha', [[3, 99]])).toBe('Alp[ha]')
    expect(marked('Alpha', [[9, 12]])).toBe('Alpha')
    expect(marked('Alpha', [[3, 1]])).toBe('Alpha')
    expect(
      marked('Alpha', [
        [2, 4],
        [0, 3],
      ]),
    ).toBe('[Alp][h]a')
  })
})
