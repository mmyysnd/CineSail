<script setup lang="ts">
// 数值设置的"预设 + 自定义"：下拉里是几个常用值（连同"自动""永久""不限制"这类特殊项）和一项"自定义"，
// 选了"自定义"就在下面出现数字输入框。存着的数值不在预设里时，直接显示为"自定义"并填着那个数，不悄悄改掉它。
import { computed, nextTick, ref, watch } from 'vue'
import NumberInput from '@/components/base/NumberInput.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import { t } from '@/i18n'
import { inRange } from '@/utils/number'

const CUSTOM = 'custom'

const props = withDefaults(
  defineProps<{
    presets: readonly { value: number; label: string }[]
    /** 这一项设置的名称：自定义输入框的读屏名称由它得来。 */
    label: string
    /** 自定义时能填的范围。 */
    min: number
    max: number
    decimals?: number
    unit?: string
    invalid?: boolean
    disabled?: boolean
    describedby?: string
  }>(),
  { decimals: 0 },
)

/** 当前的数值；选了"自定义"而没填、或填的数不在范围里时是 NaN，由用它的表单提示。 */
const model = defineModel<number>({ required: true })

const input = ref<InstanceType<typeof NumberInput> | null>(null)
const isPreset = (value: number) => props.presets.some((preset) => preset.value === value)
const fits = (value: number) => inRange(value, { min: props.min, max: props.max })
const custom = ref(!isPreset(model.value))
/** 自定义输入框里填着的数。超出范围的也照样留在框里给人改，只是不交出去。 */
const typed = ref(custom.value ? model.value : NaN)
/** 自己最后交出去的数值：用来分辨数值是在这里填的，还是外面换的（撤销、重新载入）。 */
let own = model.value

function commit(value: number) {
  own = value
  model.value = value
}

// 外面换了数值：按新数值决定显示哪一项预设，还是"自定义"。
// 自己填的不重新判断，否则正在填的数字恰好等于某项预设时，输入框会在手底下消失。
watch(model, (value) => {
  if (Object.is(value, own)) return
  own = value
  custom.value = !isPreset(value)
  typed.value = custom.value ? value : NaN
})

const options = computed(() => [
  ...props.presets.map((preset) => ({ value: String(preset.value), label: preset.label })),
  { value: CUSTOM, label: t('c.num.custom') },
])

const choice = computed({
  get: () => (custom.value ? CUSTOM : String(model.value)),
  set: (value: string) => {
    if (value !== CUSTOM) {
      custom.value = false
      commit(Number(value))
      return
    }
    custom.value = true
    // 原来的数值本身能填就接着用，方便在它的基础上改；"自动""永久"这类特殊项不是能填的数，留空等着填。
    typed.value = fits(model.value) ? model.value : NaN
    commit(typed.value)
    void nextTick(() => input.value?.focus())
  },
})

// 填 0 不等于选了"自动""永久"那一项：不在范围里的数一律不算数。
const amount = computed({
  get: () => typed.value,
  set: (value: number) => {
    typed.value = value
    commit(fits(value) ? value : NaN)
  },
})
const inputLabel = computed(() =>
  props.unit
    ? t('c.num.customUnit', { name: props.label, unit: props.unit })
    : t('c.num.customOf', { name: props.label }),
)
</script>

<template>
  <div class="preset">
    <SelectInput
      v-model="choice"
      :options="options"
      :invalid="invalid && !custom"
      :disabled="disabled"
      :describedby="describedby"
    />
    <NumberInput
      v-if="custom"
      ref="input"
      v-model="amount"
      :min="min"
      :max="max"
      :decimals="decimals"
      :unit="unit"
      :invalid="invalid"
      :disabled="disabled"
      :describedby="describedby"
      :aria-label="inputLabel"
    />
  </div>
</template>

<style>
/* 自定义输入框紧跟在下拉框下面，比两项设置之间的间距（16px）近，看得出是同一项。 */
.preset > .num {
  margin-top: 8px;
}
</style>
