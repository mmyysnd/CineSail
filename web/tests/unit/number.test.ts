import { describe, expect, it } from 'vitest'
import {
  cleanNumberText,
  inRange,
  numberLength,
  numberText,
  parseNumberText,
  validNumber,
} from '@/utils/number'

describe('cleanNumberText', () => {
  it('只留数字', () => {
    expect(cleanNumberText('12')).toBe('12')
    expect(cleanNumberText('a4x5-e')).toBe('45')
    expect(cleanNumberText(' 1,024 ')).toBe('1024')
    expect(cleanNumberText('-3')).toBe('3')
    expect(cleanNumberText('1e3')).toBe('13')
    expect(cleanNumberText('')).toBe('')
  })

  it('整数不收小数点', () => {
    expect(cleanNumberText('2.5')).toBe('25')
  })

  it('全角数字换成半角', () => {
    expect(cleanNumberText('１２３')).toBe('123')
    expect(cleanNumberText('２．５', 1)).toBe('2.5')
    expect(cleanNumberText('2。5', 1)).toBe('2.5')
  })

  it('小数只留一个小数点和规定的位数', () => {
    expect(cleanNumberText('2.55', 1)).toBe('2.5')
    expect(cleanNumberText('2.5.5', 1)).toBe('2.5')
    expect(cleanNumberText('1.234', 2)).toBe('1.23')
    expect(cleanNumberText('12', 1)).toBe('12')
  })

  it('填到一半的小数留着', () => {
    expect(cleanNumberText('2.', 1)).toBe('2.')
    expect(cleanNumberText('.5', 1)).toBe('.5')
  })
})

describe('parseNumberText', () => {
  it('读出数值', () => {
    expect(parseNumberText('45')).toBe(45)
    expect(parseNumberText('2.5')).toBe(2.5)
    expect(parseNumberText('2.')).toBe(2)
    expect(parseNumberText('.5')).toBe(0.5)
    expect(parseNumberText('007')).toBe(7)
    expect(parseNumberText('0')).toBe(0)
  })

  it('没填或读不出来是 NaN', () => {
    expect(parseNumberText('')).toBeNaN()
    expect(parseNumberText('.')).toBeNaN()
    expect(parseNumberText('1.2.3')).toBeNaN()
    expect(parseNumberText('abc')).toBeNaN()
    expect(parseNumberText('-1')).toBeNaN()
  })
})

describe('numberText', () => {
  it('数值写回输入框', () => {
    expect(numberText(45)).toBe('45')
    expect(numberText(2.5)).toBe('2.5')
    expect(numberText(0)).toBe('0')
  })

  it('没有数值时是空的', () => {
    expect(numberText(NaN)).toBe('')
    expect(numberText(Infinity)).toBe('')
  })

  it('一位小数来回换算不走样', () => {
    // 码率上限按 Mbps 填、按 kbps 存：填进去的和换回来的必须是同一个数。
    for (let tenths = 1; tenths <= 2000; tenths++) {
      const typed = parseNumberText(String(tenths / 10))
      const stored = Math.round(typed * 1000)
      expect(stored).toBe(tenths * 100)
      expect(Object.is(stored / 1000, typed)).toBe(true)
    }
  })
})

describe('inRange', () => {
  it('两端都算在内', () => {
    const range = { min: 1, max: 128 }
    expect(inRange(1, range)).toBe(true)
    expect(inRange(128, range)).toBe(true)
    expect(inRange(0, range)).toBe(false)
    expect(inRange(129, range)).toBe(false)
    expect(inRange(0.1, { min: 0.1, max: 10 })).toBe(true)
  })

  it('没填不算在范围内', () => {
    expect(inRange(NaN, { min: 0, max: 10 })).toBe(false)
  })
})

describe('validNumber', () => {
  it('范围内的整数可以保存', () => {
    const rule = { min: 1, max: 365 }
    expect(validNumber(1, rule)).toBe(true)
    expect(validNumber(45, rule)).toBe(true)
    expect(validNumber(365, rule)).toBe(true)
    expect(validNumber(0, rule)).toBe(false)
    expect(validNumber(366, rule)).toBe(false)
    expect(validNumber(7.5, rule)).toBe(false)
    expect(validNumber(NaN, rule)).toBe(false)
  })

  it('特殊值在范围之外也可以保存', () => {
    const rule = { min: 1, max: 128, special: 0 }
    expect(validNumber(0, rule)).toBe(true)
    expect(validNumber(128, rule)).toBe(true)
    expect(validNumber(-1, rule)).toBe(false)
    expect(validNumber(129, rule)).toBe(false)
  })
})

describe('numberLength', () => {
  it('按最大值的位数算', () => {
    expect(numberLength(128)).toBe(3)
    expect(numberLength(1024)).toBe(4)
    expect(numberLength(1_048_576)).toBe(7)
  })

  it('小数另加小数点与小数位', () => {
    expect(numberLength(1_048_576, 1)).toBe(9)
    expect(numberLength(1000, 2)).toBe(7)
  })
})
