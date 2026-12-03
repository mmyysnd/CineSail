// 数字输入框用到的几件小事：整理正在填的文字、读成数值、检查范围。

export interface NumberRange {
  min: number
  max: number
}

/** 一项数值设置能存什么：范围内的整数，以及范围之外另外允许的特殊值（"自动""永久""不限制"这类）。 */
export interface NumberRule extends NumberRange {
  special?: number
}

/**
 * 把输入框里的文字整理成数字的写法：全角数字与句号换成半角，其余字符去掉；
 * decimals 为 0 时只留整数，否则留一个小数点和至多 decimals 位小数。
 */
export function cleanNumberText(text: string, decimals = 0): string {
  const half = text.replace(/[０-９．。]/g, (ch) =>
    ch === '．' || ch === '。' ? '.' : String.fromCharCode(ch.charCodeAt(0) - 0xfee0),
  )
  if (decimals <= 0) return half.replace(/\D/g, '')
  const [whole = '', ...rest] = half.replace(/[^\d.]/g, '').split('.')
  return rest.length ? `${whole}.${rest.join('').slice(0, decimals)}` : whole
}

/** 把整理过的文字读成数值；没填或读不出来时是 NaN（与原生输入框的 valueAsNumber 一致）。 */
export function parseNumberText(text: string): number {
  return /^(\d+\.?\d*|\.\d+)$/.test(text) ? Number(text) : NaN
}

/** 数值写回输入框时的文字；NaN 写成空。 */
export function numberText(value: number): string {
  return Number.isFinite(value) ? String(value) : ''
}

/** 是不是一个落在范围内的数值。 */
export function inRange(value: number, range: NumberRange): boolean {
  return Number.isFinite(value) && value >= range.min && value <= range.max
}

/** 数值能不能存：是那个特殊值，或者是落在范围内的整数。没填（NaN）不行。 */
export function validNumber(value: number, rule: NumberRule): boolean {
  return value === rule.special || (Number.isInteger(value) && inRange(value, rule))
}

/** 输入框最多需要容纳几个字符：最大值的整数位，加上小数点与小数位。 */
export function numberLength(max: number, decimals = 0): number {
  return String(Math.trunc(max)).length + (decimals > 0 ? decimals + 1 : 0)
}
