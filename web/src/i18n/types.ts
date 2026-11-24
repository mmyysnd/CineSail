/** 除 other 之外的复数形式。中文只有 other；英文另有 one；其他语言按各自规则选用。 */
type PluralForm = 'zero' | 'one' | 'two' | 'few' | 'many'

/**
 * 一份语言包必须满足的形状：实现基准语言（zh-CN）的全部键；
 * 基准里以 `.other` 结尾的键，可以额外提供该语言需要的复数形式（如 `.one`）。
 * 缺键或多出不认识的键时，类型检查失败。
 */
export type Messages<Base> = { [K in keyof Base]: string } & {
  [K in keyof Base as K extends `${infer P}.other` ? `${P}.${PluralForm}` : never]?: string
}
