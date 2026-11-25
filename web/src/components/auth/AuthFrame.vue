<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { fetchWall } from '@/api/wall'
import Logo from '@/components/base/Logo.vue'
import LangMenu from '@/components/shell/LangMenu.vue'
import ThemeToggle from '@/components/shell/ThemeToggle.vue'
import { useSiteStore } from '@/stores/site'

defineProps<{
  wide?: boolean
  /** 不要顶栏：初始化向导的第一步就是选语言和外观，不需要再放一份。 */
  plain?: boolean
}>()

/** 一列 12 张，与原型一致。 */
const TILES = 12
const posters = ref<string[]>([])
const site = useSiteStore()
const loading = new AbortController()

/**
 * 第 column 列第 tile 张放哪张海报（都从 0 数起）。排法与原型一致：每列顺着往下排，相邻两列错开 5 张。
 * 海报不够排满一列时，空出来的位置留给渐变色块，同一列里不会重复出现同一张。
 */
function posterAt(column: number, tile: number): string | undefined {
  return posters.value[(column * 5 + tile) % Math.max(posters.value.length, TILES)]
}

function reveal(event: Event) {
  ;(event.target as HTMLElement).classList.add('on')
}

// 海报墙只是背景：取不到就保持色块，不提示也不重试。初始化完成之前片库是空的，不用去取。
onMounted(async () => {
  if (!site.setupDone) return
  try {
    posters.value = await fetchWall(loading.signal)
  } catch {
    posters.value = []
  }
})
onBeforeUnmount(() => loading.abort())
</script>

<template>
  <main class="auth" :class="{ plain }">
    <!-- 海报墙：底下是抽象的渐变色块，片库里有海报时盖在上面淡入；没有海报、加载失败时留着色块。 -->
    <div class="wall" aria-hidden="true">
      <div
        v-for="column in 9"
        :key="column"
        class="wall-col"
        :style="{ '--d': `${58 + (column - 1) * 9}s`, '--o': column % 2 ? 1 : -1 }"
      >
        <span v-for="tile in TILES" :key="tile" class="wall-tile" :class="`tone-${(column + tile) % 4}`">
          <img
            v-if="posterAt(column - 1, tile - 1)"
            :src="posterAt(column - 1, tile - 1)"
            alt=""
            loading="lazy"
            decoding="async"
            @load="reveal"
          />
        </span>
      </div>
    </div>
    <div class="wall-scrim" aria-hidden="true" />
    <header v-if="!plain" class="auth-top">
      <RouterLink to="/" aria-label="CineSail"><Logo :size="24" /></RouterLink>
      <div class="auth-tools"><LangMenu /><ThemeToggle /></div>
    </header>
    <div class="auth-card glass" :class="{ wide }"><slot /></div>
  </main>
</template>

<style>
/* 登录 / 初始化的页面框架：数值逐项取自原型 app.css 的「登录 / 初始化」一段。 */
.auth {
  position: relative;
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 96px 20px 48px;
  overflow: hidden;
}
/* 没有顶栏时上下留白相同，卡片落在正中。 */
.auth.plain {
  padding: 48px 20px;
}
.wall {
  position: absolute;
  inset: -18% -10%;
  display: grid;
  grid-template-columns: repeat(9, 1fr);
  gap: 16px;
  /* 各列比墙高得多：让它们在墙上垂直居中、上下多出一样长，再各自上下漂移。
     原型是顶端对齐，漂移到靠下的一头时列的顶端会掉进屏幕里露出空白（刚进页面时一半的列正好在那一头）。 */
  align-content: center;
  transform: rotate(-8deg) scale(1.08);
  opacity: 0.85;
  pointer-events: none;
}
.wall-col {
  display: grid;
  gap: 16px;
  align-content: start;
  animation: drift var(--d) linear infinite alternate;
}
.wall-tile {
  position: relative;
  overflow: hidden;
  width: 100%;
  aspect-ratio: 2/3;
  border-radius: 14px;
  background: linear-gradient(150deg, var(--surface-3), var(--accent-soft));
}
/* 海报盖在色块上，加载完成后淡入（与其他图片的淡入一致）。 */
.wall-tile > img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0;
  transition: opacity 0.6s var(--ease);
}
.wall-tile > img.on {
  opacity: 1;
}
.wall-tile.tone-1 {
  background: linear-gradient(30deg, var(--accent-soft), var(--surface));
}
.wall-tile.tone-2 {
  background: linear-gradient(140deg, var(--surface), var(--surface-3));
}
.wall-tile.tone-3 {
  background: linear-gradient(45deg, var(--surface-2), var(--accent-soft));
}
@keyframes drift {
  from {
    transform: translateY(calc(var(--o) * -9%));
  }
  to {
    transform: translateY(calc(var(--o) * 9%));
  }
}
.wall-scrim {
  position: absolute;
  inset: 0;
  background: radial-gradient(
    90% 70% at 50% 46%,
    color-mix(in srgb, var(--bg) 62%, transparent),
    color-mix(in srgb, var(--bg) 92%, transparent) 90%
  );
  pointer-events: none;
}
.auth-top {
  position: absolute;
  inset: 0 0 auto 0;
  z-index: 3;
  height: 72px;
  padding: 0 var(--gutter);
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.auth-tools {
  display: flex;
  align-items: center;
  gap: 4px;
}
/* 与 .glass 同用：卡片的底色比普通玻璃更实。 */
.auth-card,
.auth-card.glass {
  position: relative;
  z-index: 2;
  width: min(100%, 420px);
  /* 内容再宽也不把卡片撑出屏幕。 */
  min-width: 0;
  padding: 40px 36px 30px;
  border-radius: var(--r-xl);
  display: grid;
  gap: 18px;
  box-shadow: var(--shadow-pop);
  background: var(--glass-strong);
}
.auth-card.wide {
  width: min(100%, 520px);
}
.auth-form {
  display: grid;
  gap: 18px;
  min-width: 0;
}
.auth-card h1 {
  font-size: var(--fs-32);
  font-weight: 700;
  letter-spacing: 0.01em;
  line-height: 1.2;
}
/* 换步骤后焦点落在标题上，方便读屏接着往下读；标题本身不需要焦点框。 */
.auth-card h1:focus {
  outline: none;
}
.auth-card h1 + p {
  color: var(--text-2);
  margin-top: -10px;
  line-height: 1.6;
}
.auth-alt {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 2px;
  font-size: var(--fs-13);
  font-weight: 550;
  color: var(--text-2);
  padding: 6px;
  transition: color var(--t-fast);
}
.auth-alt:hover {
  color: var(--text);
}
.auth-alt[disabled] {
  opacity: 0.4;
  pointer-events: none;
}
@media (max-width: 820px) {
  .wall {
    grid-template-columns: repeat(5, 1fr);
    inset: -10% -30%;
  }
  .wall-col:nth-child(n + 6) {
    display: none;
  }
  .auth {
    padding: 84px 14px 30px;
    align-items: start;
  }
  .auth.plain {
    padding: 30px 14px;
  }
  .auth-card,
  .auth-card.glass {
    padding: 30px 22px 22px;
    border-radius: var(--r-l);
  }
}
@media (prefers-reduced-motion: reduce) {
  .wall-col {
    animation: none;
  }
}
</style>
