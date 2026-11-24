import prettier from '@vue/eslint-config-prettier'
import vue from 'eslint-plugin-vue'
import tseslint from 'typescript-eslint'

export default tseslint.config(
  { ignores: ['dist/', 'node_modules/', 'coverage/', 'test-results/', 'playwright-report/'] },
  ...tseslint.configs.recommended,
  ...vue.configs['flat/recommended'],
  {
    files: ['**/*.vue'],
    languageOptions: {
      parserOptions: { parser: tseslint.parser },
    },
  },
  {
    rules: {
      '@typescript-eslint/no-explicit-any': 'error',
      // 界面文字必须走多语言模块；模板里只允许出现品牌名与纯符号。
      'vue/no-bare-strings-in-template': [
        'error',
        {
          allowlist: ['CineSail', '影帆', '·', '/', '-', '—', ':', '(', ')', ',', '.', '%', '+', '×'],
          attributes: {
            '/.+/': ['title', 'aria-label', 'aria-placeholder', 'aria-roledescription', 'aria-valuetext'],
            input: ['placeholder'],
            textarea: ['placeholder'],
            img: ['alt'],
          },
          directives: ['v-text'],
        },
      ],
      // 组件文件名按 docs/03-frontend-engineering.md 的清单命名（Logo、Home 等单个词）。
      'vue/multi-word-component-names': 'off',
      // 可选属性的类型已经由 TypeScript 表达，不传就是 undefined，不需要再逐个写默认值。
      'vue/require-default-prop': 'off',
      'vue/block-lang': ['error', { script: { lang: 'ts' } }],
      'vue/component-api-style': ['error', ['script-setup']],
    },
  },
  prettier,
)
