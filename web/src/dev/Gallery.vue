<script setup lang="ts">
// 组件陈列页：只在开发时存在。把设计系统里的每个部件和它的各种状态摆在一起，
// 方便与设计原型逐项比对。悬停、聚焦这类状态用鼠标和 Tab 键实际操作来看。
import { storeToRefs } from 'pinia'
import { computed, onBeforeUnmount, ref } from 'vue'
import Banner from '@/components/base/Banner.vue'
import Btn from '@/components/base/Btn.vue'
import Chip from '@/components/base/Chip.vue'
import Confirm from '@/components/base/Confirm.vue'
import Drawer from '@/components/base/Drawer.vue'
import Dropdown from '@/components/base/Dropdown.vue'
import Field from '@/components/base/Field.vue'
import Icon from '@/components/base/Icon.vue'
import IconBtn from '@/components/base/IconBtn.vue'
import { fillIcons, strokeIcons, type IconName } from '@/components/base/icons'
import Logo from '@/components/base/Logo.vue'
import MenuItem from '@/components/base/MenuItem.vue'
import NumberInput from '@/components/base/NumberInput.vue'
import Popover from '@/components/base/Popover.vue'
import Seg from '@/components/base/Seg.vue'
import SelectInput from '@/components/base/SelectInput.vue'
import Switch from '@/components/base/Switch.vue'
import Tag from '@/components/base/Tag.vue'
import TextInput from '@/components/base/TextInput.vue'
import { toast } from '@/components/base/toast'
import Art from '@/components/media/Art.vue'
import EmptyState from '@/components/media/EmptyState.vue'
import ErrorState from '@/components/media/ErrorState.vue'
import Poster from '@/components/media/Poster.vue'
import RankedCard from '@/components/media/RankedCard.vue'
import Scroller from '@/components/media/Scroller.vue'
import SkeletonCard from '@/components/media/SkeletonCard.vue'
import WideCard from '@/components/media/WideCard.vue'
import { lang, languages, setLang, t, translate, type LangId, type Params } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useShellStore } from '@/stores/shell'
import { useSiteStore } from '@/stores/site'
import { setTheme, themeChoice, themes, type ThemeChoice } from '@/theme'
import { isMockOn } from './index'
import { mockArt, mockLibraries, mockRows, mockUser } from './mock'

const g = (key: string, params?: Params) => translate(`g.${key}`, params)

const site = useSiteStore()
const auth = useAuthStore()
const { overImage } = storeToRefs(useShellStore())

/* ── 页面顶部的开关 ── */
const themeOptions = computed(() => [
  { value: 'auto' as const, label: t('theme.auto') },
  ...themes.map((x) => ({ value: x.id, label: t(x.label), icon: x.icon })),
])
const langOptions = languages.map((l) => ({ value: l.id, label: l.name }))
const pickTheme = (choice: ThemeChoice, event?: MouseEvent) => setTheme(choice, event)
const pickLang = (id: LangId) => void setLang(id)

const signedIn = computed({
  get: () => auth.user !== null,
  set: (on) => {
    auth.user = on ? mockUser(lang.value) : null
  },
})
const asAdmin = computed({
  get: () => auth.user?.role === 'admin',
  set: (on) => {
    auth.user = mockUser(lang.value, on ? 'admin' : 'user')
  },
})
const withLibraries = computed({
  get: () => site.libraries.length > 0,
  set: (on) => {
    site.libraries = on ? mockLibraries(lang.value) : []
  },
})
const mockOn = isMockOn()

/* ── 令牌 ── */
const colors = [
  'bg',
  'bg-2',
  'surface',
  'surface-2',
  'surface-3',
  'fill',
  'fill-hover',
  'hairline',
  'hairline-strong',
  'text',
  'text-2',
  'text-3',
  'solid',
  'accent',
  'accent-soft',
  'good',
  'warn',
  'bad',
  'info',
]
const sizes = [60, 44, 32, 24, 20, 17, 15, 13, 12, 11]
const radii = ['xs', 's', 'm', 'l', 'xl', 'pill']
const iconNames = [...Object.keys(strokeIcons), ...Object.keys(fillIcons)] as IconName[]

/* ── 表单 ── */
const name = ref('')
const filled = ref('CineSail')
const wrong = ref('ab')
const kinds = computed(() => [
  { value: 'movie' as const, label: t('kind.movie') },
  { value: 'series' as const, label: t('kind.series') },
  { value: 'video' as const, label: t('kind.video') },
])
const kind = ref<'movie' | 'series' | 'video'>('movie')
const kind2 = ref<'movie' | 'series' | 'video'>('series')
const copies = ref(7)
const cacheSize = ref(20)
const rate = ref(NaN)
const swOff = ref(false)
const swOn = ref(true)
const chipOn = ref(true)
const view = ref<'grid' | 'list'>('grid')
const views = computed(() => [
  { value: 'grid' as const, label: g('form.grid'), icon: 'grid' as const },
  { value: 'list' as const, label: g('form.list'), icon: 'list' as const },
])

/* ── 浮层与提示 ── */
const askOpen = ref(false)
const dangerOpen = ref(false)
const dangerBusy = ref(false)
const drawerOpen = ref(false)
const floating = ref(false)
const retrying = ref(false)
const timers: ReturnType<typeof setTimeout>[] = []
const later = (run: () => void, ms: number) => timers.push(setTimeout(run, ms))
onBeforeUnmount(() => {
  timers.forEach(clearTimeout)
  overImage.value = false
})

function confirmDanger() {
  dangerBusy.value = true
  later(() => {
    dangerBusy.value = false
    dangerOpen.value = false
    toast(g('over.deleted'), 'trash')
  }, 1400)
}
function showFloat() {
  floating.value = true
  later(() => (floating.value = false), 3200)
}
function retry() {
  retrying.value = true
  later(() => (retrying.value = false), 1400)
}

/* ── 卡片 ── */
const rows = computed(() => mockRows(lang.value))
const resumeRow = computed(() => rows.value.find((r) => r.kind === 'resume'))
const posterRow = computed(() => rows.value.find((r) => r.kind === 'recent'))
const rankedItems = computed(() => posterRow.value?.items.slice(0, 6) ?? [])
const backdrop = `url("${mockArt(212, 'wide')}")`
</script>

<template>
  <div class="page gal">
    <header class="page-h">
      <div>
        <h1>{{ g('title') }}</h1>
        <p>{{ g('intro') }}</p>
      </div>
    </header>

    <section class="g-sec">
      <h2>{{ g('sec.controls') }}</h2>
      <div class="g-ctl">
        <div class="g-opt">
          <span>{{ t('nav.appearance') }}</span>
          <Seg
            :options="themeOptions"
            :label="t('nav.appearance')"
            :model-value="themeChoice"
            @pick="pickTheme"
          />
        </div>
        <div class="g-opt">
          <span>{{ t('nav.language') }}</span>
          <Seg :options="langOptions" :label="t('nav.language')" :model-value="lang" @pick="pickLang" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.overImage') }}</span>
          <Switch v-model="overImage" :label="g('ctl.overImage')" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.libraries') }}</span>
          <Switch v-model="withLibraries" :label="g('ctl.libraries')" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.search') }}</span>
          <Switch v-model="site.features.search" :label="g('ctl.search')" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.account') }}</span>
          <Switch v-model="site.features.account" :label="g('ctl.account')" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.signedIn') }}</span>
          <Switch v-model="signedIn" :label="g('ctl.signedIn')" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.admin') }}</span>
          <Switch v-model="asAdmin" :label="g('ctl.admin')" :disabled="!signedIn" />
        </div>
        <div class="g-opt">
          <span>{{ g('ctl.mock') }}</span>
          <a v-if="mockOn" class="btn sm" href="?mock=0">{{ g('ctl.mockOff') }}</a>
          <a v-else class="btn sm" href="?mock=1">{{ g('ctl.mockOn') }}</a>
        </div>
      </div>
      <p class="g-note">{{ g('ctl.note') }}</p>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.color') }}</h2>
      <div class="g-swatches">
        <figure v-for="c in colors" :key="c">
          <i :style="{ background: `var(--${c})` }" />
          <figcaption>{{ `--${c}` }}</figcaption>
        </figure>
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.type') }}</h2>
      <div class="g-type">
        <div v-for="n in sizes" :key="n">
          <code>{{ `--fs-${n}` }}</code>
          <span :style="{ fontSize: `var(--fs-${n})` }">{{ g('type.sample') }}</span>
        </div>
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.radius') }}</h2>
      <div class="g-row">
        <figure v-for="r in radii" :key="r" class="g-radius">
          <i :style="{ borderRadius: `var(--r-${r})` }" />
          <figcaption>{{ `--r-${r}` }}</figcaption>
        </figure>
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.icons') }}</h2>
      <div class="g-icons">
        <figure v-for="n in iconNames" :key="n">
          <Icon :name="n" :size="24" />
          <figcaption>{{ n }}</figcaption>
        </figure>
      </div>
      <h3>{{ g('sec.logo') }}</h3>
      <div class="g-row">
        <Logo />
        <Logo :size="30" class="g-logo-lg" />
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.buttons') }}</h2>
      <h3>{{ g('state.default') }}</h3>
      <div class="g-row">
        <Btn>{{ g('btn.plain') }}</Btn>
        <Btn variant="solid">{{ g('btn.solid') }}</Btn>
        <Btn variant="accent">{{ g('btn.accent') }}</Btn>
        <Btn variant="danger">{{ g('btn.danger') }}</Btn>
        <Btn variant="ghost">{{ g('btn.ghost') }}</Btn>
        <Btn to="/">{{ g('btn.link') }}</Btn>
      </div>
      <h3>{{ g('btn.sizes') }}</h3>
      <div class="g-row">
        <Btn variant="solid" size="sm">{{ g('btn.small') }}</Btn>
        <Btn variant="solid">{{ g('btn.medium') }}</Btn>
        <Btn variant="solid" size="lg">{{ g('btn.large') }}</Btn>
        <Btn variant="solid" size="lg" icon="play" :icon-size="20">{{ t('act.play') }}</Btn>
        <Btn size="lg" icon="info" :icon-size="20">{{ t('act.details') }}</Btn>
        <Btn icon="heart">{{ t('act.fav') }}</Btn>
        <Btn size="sm" icon="refresh" :icon-size="16">{{ t('act.retry') }}</Btn>
      </div>
      <h3>{{ g('state.disabled') }}</h3>
      <div class="g-row">
        <Btn disabled>{{ g('btn.plain') }}</Btn>
        <Btn variant="solid" disabled>{{ g('btn.solid') }}</Btn>
        <Btn variant="accent" disabled>{{ g('btn.accent') }}</Btn>
        <Btn variant="danger" disabled>{{ g('btn.danger') }}</Btn>
        <Btn variant="ghost" disabled>{{ g('btn.ghost') }}</Btn>
      </div>
      <h3>{{ g('state.busy') }}</h3>
      <div class="g-row">
        <Btn busy>{{ t('act.save') }}</Btn>
        <Btn variant="solid" busy>{{ t('act.save') }}</Btn>
        <Btn variant="danger" busy>{{ g('btn.danger') }}</Btn>
      </div>
      <h3>{{ g('btn.block') }}</h3>
      <div class="g-narrow">
        <Btn variant="solid" block>{{ t('nav.login') }}</Btn>
      </div>
      <h3>{{ g('btn.icon') }}</h3>
      <div class="g-row">
        <IconBtn icon="globe" :label="t('nav.language')" />
        <IconBtn icon="heart" :label="t('act.fav')" filled />
        <IconBtn icon="heartFill" :label="t('act.unfav')" filled />
        <IconBtn icon="x" :label="t('act.close')" filled large />
        <IconBtn icon="globe" :label="t('nav.language')" disabled />
        <IconBtn icon="heart" :label="t('act.fav')" filled disabled />
      </div>
      <h3>{{ g('btn.onImage') }}</h3>
      <div class="g-image on-img" :style="{ backgroundImage: backdrop }">
        <Btn variant="solid" icon="play">{{ t('act.play') }}</Btn>
        <Btn class="glassy" icon="info">{{ t('act.details') }}</Btn>
        <IconBtn icon="heart" :label="t('act.fav')" glassy />
        <IconBtn icon="check" :label="t('act.markSeen')" glassy large />
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.forms') }}</h2>
      <div class="g-forms">
        <Field v-slot="f" :label="g('form.name')" :hint="g('form.nameHint')">
          <TextInput v-model="name" :placeholder="g('form.namePh')" :describedby="f.describedby" />
        </Field>
        <Field :label="g('form.filled')">
          <TextInput v-model="filled" />
        </Field>
        <Field v-slot="f" :label="g('form.password')" :error="g('form.passwordErr')">
          <TextInput v-model="wrong" type="password" :invalid="f.invalid" :describedby="f.describedby" />
        </Field>
        <Field :label="g('form.off')">
          <TextInput model-value="CineSail" disabled />
        </Field>
        <Field :label="g('form.kind')">
          <SelectInput v-model="kind" :options="kinds" />
        </Field>
        <Field v-slot="f" :label="g('form.kind')" :error="g('form.kindErr')">
          <SelectInput v-model="kind2" :options="kinds" :invalid="f.invalid" :describedby="f.describedby" />
        </Field>
        <Field :label="g('form.kindOff')">
          <SelectInput v-model="kind" :options="kinds" disabled />
        </Field>
        <Field :label="g('form.number')">
          <NumberInput v-model="copies" :min="1" :max="365" />
        </Field>
        <Field :label="g('form.numberUnit')">
          <NumberInput v-model="cacheSize" :min="1" :max="1048576" :unit="g('form.unitGb')" />
        </Field>
        <Field v-slot="f" :label="g('form.numberDec')" :error="g('form.numberErr')">
          <NumberInput
            v-model="rate"
            :min="0.1"
            :max="1000"
            :decimals="1"
            :unit="g('form.unitMbps')"
            :invalid="f.invalid"
            :describedby="f.describedby"
          />
        </Field>
        <Field :label="g('form.numberOff')">
          <NumberInput :model-value="20" :min="1" :max="1048576" :unit="g('form.unitGb')" disabled />
        </Field>
      </div>

      <h3>{{ g('form.switch') }}</h3>
      <div class="g-row">
        <Switch v-model="swOff" :label="g('form.switch')" />
        <Switch v-model="swOn" :label="g('form.switch')" />
        <Switch :model-value="false" :label="g('form.switch')" disabled />
        <Switch :model-value="true" :label="g('form.switch')" disabled />
      </div>

      <h3>{{ g('form.seg') }}</h3>
      <div class="g-row">
        <Seg v-model="view" :options="views" :label="g('form.seg')" />
        <Seg v-model="kind" :options="kinds" :label="g('form.kind')" />
        <Seg :model-value="'series'" :options="kinds" :label="g('form.kind')" disabled />
      </div>

      <h3>{{ g('form.chip') }}</h3>
      <div class="g-row">
        <Chip>{{ g('form.chipPlain') }}</Chip>
        <Chip :on="chipOn" @click="chipOn = !chipOn">{{ g('form.chipToggle') }}</Chip>
        <Chip icon="sliders">{{ g('form.chipIcon') }}</Chip>
        <Chip :count="128">{{ t('kind.movie') }}</Chip>
        <Chip disabled>{{ g('state.disabled') }}</Chip>
        <Dropdown v-model="kind" :options="kinds" :label="g('form.kind')" icon="sort" align="left" />
        <Dropdown v-model="kind" :options="kinds" :label="g('form.kind')" icon="sort" disabled />
      </div>

      <h3>{{ g('form.tag') }}</h3>
      <div class="g-row">
        <Tag>{{ g('tag.plain') }}</Tag>
        <Tag tone="good" icon="check">{{ g('tag.good') }}</Tag>
        <Tag tone="warn">{{ g('tag.warn') }}</Tag>
        <Tag tone="bad" icon="warn">{{ g('tag.bad') }}</Tag>
        <Tag tone="info">{{ g('tag.info') }}</Tag>
        <Tag tone="gold" icon="star">{{ g('tag.gold') }}</Tag>
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.menus') }}</h2>
      <div class="g-row">
        <Popover :label="g('menu.more')" align="left">
          <template #trigger="{ attrs }">
            <Btn icon="more" v-bind="attrs">{{ g('menu.down') }}</Btn>
          </template>
          <div class="menu-head">
            <b>{{ g('menu.headT') }}</b>
            <span>{{ g('menu.headD') }}</span>
          </div>
          <div class="menu-sep" role="separator" />
          <MenuItem icon="heart">{{ t('act.fav') }}</MenuItem>
          <MenuItem icon="check">{{ t('act.markSeen') }}</MenuItem>
          <MenuItem icon="refresh" :hint="g('menu.hint')">{{ g('menu.withHint') }}</MenuItem>
          <MenuItem icon="lock" disabled>{{ g('state.disabled') }}</MenuItem>
          <div class="menu-sep" role="separator" />
          <MenuItem icon="trash">{{ g('btn.danger') }}</MenuItem>
        </Popover>
        <Popover :label="g('menu.more')" align="left" up>
          <template #trigger="{ attrs }">
            <Btn icon="more" v-bind="attrs">{{ g('menu.up') }}</Btn>
          </template>
          <MenuItem v-for="k in kinds" :key="k.value" :checked="k.value === kind" @click="kind = k.value">
            {{ k.label }}
          </MenuItem>
        </Popover>
        <Popover :label="g('menu.more')">
          <template #trigger="{ attrs }">
            <IconBtn icon="more" :label="g('menu.more')" filled v-bind="attrs" />
          </template>
          <MenuItem icon="heart">{{ t('act.fav') }}</MenuItem>
          <MenuItem icon="check">{{ t('act.markSeen') }}</MenuItem>
        </Popover>
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.overlays') }}</h2>
      <div class="g-row">
        <Btn @click="askOpen = true">{{ g('over.ask') }}</Btn>
        <Btn variant="danger" @click="dangerOpen = true">{{ g('over.danger') }}</Btn>
        <Btn @click="drawerOpen = true">{{ g('over.drawer') }}</Btn>
        <Btn @click="toast(g('over.toastText'))">{{ g('over.toast') }}</Btn>
        <Btn @click="toast(t('toast.faved'), 'heartFill')">{{ g('over.toastIcon') }}</Btn>
        <Btn @click="showFloat">{{ g('over.float') }}</Btn>
      </div>
      <Confirm
        v-model:open="askOpen"
        :title="g('over.askT')"
        :message="g('over.askD')"
        @confirm="askOpen = false"
      />
      <Confirm
        v-model:open="dangerOpen"
        danger
        :busy="dangerBusy"
        :title="g('over.dangerT')"
        :message="g('over.dangerD')"
        :confirm-label="g('btn.danger')"
        @confirm="confirmDanger"
      />
      <Drawer v-model:open="drawerOpen" :title="g('over.drawerT')" :subtitle="g('over.drawerD')">
        <div class="dr-g">
          <h3>{{ g('over.group1') }}</h3>
          <Field v-slot="f" :label="g('form.name')" :hint="g('form.nameHint')">
            <TextInput v-model="name" :placeholder="g('form.namePh')" :describedby="f.describedby" />
          </Field>
          <Field :label="g('form.kind')">
            <SelectInput v-model="kind" :options="kinds" />
          </Field>
        </div>
        <div class="dr-g">
          <h3>{{ g('over.group2') }}</h3>
          <div class="g-opt">
            <span>{{ g('form.switch') }}</span>
            <Switch v-model="swOn" :label="g('form.switch')" />
          </div>
        </div>
        <template #footer="{ close }">
          <Btn variant="ghost" @click="close">{{ t('act.cancel') }}</Btn>
          <Btn variant="solid" @click="close">{{ t('act.save') }}</Btn>
        </template>
      </Drawer>
      <Transition name="banner-pop">
        <Banner v-if="floating" float tone="warn">{{ t('state.offline') }}</Banner>
      </Transition>

      <h3>{{ g('sec.banners') }}</h3>
      <div class="g-stack">
        <Banner>{{ g('banner.info') }}</Banner>
        <Banner tone="good">{{ g('banner.good') }}</Banner>
        <Banner tone="warn">
          {{ g('banner.warn') }}
          <template #action>
            <Btn size="sm">{{ t('act.retry') }}</Btn>
          </template>
        </Banner>
        <Banner tone="bad">{{ g('banner.bad') }}</Banner>
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.states') }}</h2>
      <div class="g-two">
        <div class="g-frame">
          <EmptyState icon="heart" :title="t('me.noFavT')" :text="t('me.noFavD')">
            <Btn variant="solid" to="/">{{ t('act.browse') }}</Btn>
          </EmptyState>
        </div>
        <div class="g-frame">
          <ErrorState :busy="retrying" @retry="retry" />
        </div>
      </div>
      <h3>{{ g('state.skeleton') }}</h3>
      <div class="g-cards">
        <SkeletonCard v-for="n in 4" :key="n" />
        <SkeletonCard v-for="n in 2" :key="n" wide />
      </div>
      <div class="g-lines">
        <div class="sk sk-line" />
        <div class="sk sk-line" />
        <div class="sk sk-line short" />
      </div>
    </section>

    <section class="g-sec">
      <h2>{{ g('sec.art') }}</h2>
      <div class="g-cards">
        <figure class="card">
          <div class="ph poster" />
          <figcaption class="card-s">{{ g('state.loading') }}</figcaption>
        </figure>
        <figure class="card">
          <Art :src="mockArt(168)" :title="g('type.sample')" />
          <figcaption class="card-s">{{ g('state.loaded') }}</figcaption>
        </figure>
        <figure class="card">
          <Art :title="g('art.title')" :sub="2024" />
          <figcaption class="card-s">{{ g('state.missing') }}</figcaption>
        </figure>
        <figure class="card">
          <Art src="/dev/missing-art.jpg" :title="g('art.title')" :sub="2024" />
          <figcaption class="card-s">{{ g('state.broken') }}</figcaption>
        </figure>
        <figure class="card wide">
          <Art :src="mockArt(28, 'wide')" :title="g('art.title')" shape="wide" />
          <figcaption class="card-s">{{ g('state.loaded') }}</figcaption>
        </figure>
        <figure class="card wide">
          <Art :title="g('art.title')" :sub="2024" shape="wide" />
          <figcaption class="card-s">{{ g('state.missing') }}</figcaption>
        </figure>
      </div>
    </section>

    <section class="g-sec g-bleed">
      <h2>{{ g('sec.cards') }}</h2>
      <Scroller v-if="resumeRow" :title="t('home.continue')" wide>
        <WideCard v-for="item in resumeRow.items" :key="item.id" :item="item" to="/" resume />
      </Scroller>
      <Scroller v-if="posterRow" :title="t('home.recent')" to="/">
        <Poster v-for="item in posterRow.items" :key="item.id" :item="item" to="/" />
      </Scroller>
      <Scroller v-if="rankedItems.length" :title="t('home.top')" ranked>
        <RankedCard v-for="(item, n) in rankedItems" :key="item.id" :item="item" :rank="n + 1" to="/" />
      </Scroller>
    </section>
  </div>
</template>

<style scoped>
.g-sec {
  margin-top: 56px;
}
.g-sec > h2 {
  font-size: var(--fs-24);
  font-weight: 700;
  padding-bottom: 12px;
  margin-bottom: 20px;
  border-bottom: 0.5px solid var(--hairline-strong);
}
.g-sec h3 {
  margin: 26px 0 12px;
  font-size: var(--fs-12);
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-3);
}
.g-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.g-stack {
  display: grid;
  gap: 10px;
  max-width: 640px;
}
.g-narrow {
  max-width: 320px;
}
.g-note {
  margin-top: 14px;
  font-size: var(--fs-13);
  color: var(--text-3);
}
.g-ctl {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 6px 32px;
}
.g-opt {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 44px;
  font-size: var(--fs-15);
  color: var(--text-2);
}
.g-swatches,
.g-icons {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
  gap: 14px;
}
.g-swatches i {
  display: block;
  height: 56px;
  border-radius: var(--r-s);
  border: 0.5px solid var(--hairline-strong);
}
figcaption {
  margin-top: 8px;
  font: 500 var(--fs-11) / 1.3 var(--mono);
  color: var(--text-3);
}
.g-icons figure {
  display: grid;
  justify-items: center;
  padding: 14px 6px 10px;
  border-radius: var(--r-s);
  background: var(--fill);
}
.g-type {
  display: grid;
  gap: 10px;
}
.g-type > div {
  display: flex;
  align-items: baseline;
  gap: 20px;
  min-width: 0;
}
.g-type code {
  flex: none;
  width: 72px;
  font: 500 var(--fs-11) / 1 var(--mono);
  color: var(--text-3);
}
.g-type span {
  line-height: 1.2;
  font-weight: 700;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.g-radius i {
  display: block;
  width: 88px;
  height: 64px;
  background: var(--fill-hover);
}
.g-logo-lg {
  font-size: var(--fs-24);
}
.g-image {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  padding: 44px 28px;
  border-radius: var(--r-l);
  background-size: cover;
  background-position: center;
}
.g-forms {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 18px 24px;
  align-items: start;
}
.g-two {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
  gap: 18px;
}
.g-frame {
  border-radius: var(--r-l);
  border: 0.5px solid var(--hairline-strong);
}
.g-cards {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 18px;
}
.g-cards > * {
  flex: none;
  width: 168px;
  margin: 0;
}
.g-cards > .wide {
  width: 300px;
}
.g-lines {
  max-width: 420px;
  margin-top: 22px;
}
/* 滚动行自带页面两侧的留白，这里让它越过页面的内边距，和首页上的位置一致。 */
.g-bleed :deep(.row) {
  margin-left: calc(-1 * var(--gutter));
  margin-right: calc(-1 * var(--gutter));
}
</style>
