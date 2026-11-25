import { computed, getCurrentScope, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useRouter, type RouteLocationRaw } from 'vue-router'
import { fetchSuggest, fetchTrending, MAX_QUERY, reportHit } from '@/api/search'
import type { SearchItem, SearchPerson, Suggest } from '@/api/types'
import { useAuthStore } from '@/stores/auth'
import { addRecent, clearRecent, readRecent } from '@/utils/recentSearches'

/** 停下来这么久才去查，输入过程中不是敲一个字发一个请求。 */
const DEBOUNCE_MS = 150
/** 结果迟迟没回来才换成骨架；来得快时不闪。 */
const SLOW_MS = 400
/** "大家在搜"在内存里留多久，这段时间内再打开不重新取。 */
const TRENDING_FRESH_MS = 60_000

/** 预览里可以用方向键选中的一项。 */
export type SuggestOption =
  | { kind: 'item'; item: SearchItem; to: RouteLocationRaw }
  | { kind: 'person'; person: SearchPerson; to: RouteLocationRaw }
  | { kind: 'all'; to: RouteLocationRaw }

/** idle：还没输入（显示最近搜索与大家在搜）；wait：等得有点久；none：没有找到；error：没取到。 */
export type SuggestState = 'idle' | 'wait' | 'results' | 'none' | 'error'

/** 某个搜索词的结果页地址。 */
export function resultsRoute(q: string): RouteLocationRaw {
  return { path: '/search', query: { q } }
}

// 桌面的搜索框、手机的搜索层和搜索结果页共用这两份；换了账户就各自重来，不把上一个人的带过来。
const recent = ref<string[]>([])
const trending = shallowRef<string[]>([])
let recentOwner: number | null | undefined
let trendingOwner: number | null | undefined
let trendingAt = 0
let trendingRequest: AbortController | undefined

function syncOwner(id: number | null): void {
  if (recentOwner !== id) {
    recentOwner = id
    recent.value = readRecent(id)
  }
  if (trendingOwner !== id) {
    trendingOwner = id
    trendingRequest?.abort()
    trending.value = []
    trendingAt = 0
  }
}

async function loadTrending(): Promise<void> {
  if (trendingAt && Date.now() - trendingAt < TRENDING_FRESH_MS) return
  trendingRequest?.abort()
  const current = new AbortController()
  trendingRequest = current
  try {
    const titles = await fetchTrending(current.signal)
    if (current.signal.aborted) return
    trending.value = titles
    trendingAt = Date.now()
  } catch {
    // 取不到就不显示这一块，下次打开再试。
  }
}

/** 最近搜索与"大家在搜"。 */
export function useSearchShelf() {
  const auth = useAuthStore()
  const userId = computed(() => auth.user?.id ?? null)
  watch(userId, syncOwner, { immediate: true })

  function remember(text: string): void {
    syncOwner(userId.value)
    recent.value = addRecent(userId.value, text)
  }
  function forget(): void {
    clearRecent(userId.value)
    recent.value = []
  }
  function refreshTrending(): void {
    syncOwner(userId.value)
    void loadTrending()
  }
  return { recent, trending, remember, forget, refreshTrending }
}

/**
 * 搜索预览：输入后稍等片刻再查，新的输入取消旧的请求；方向键在结果间移动，回车进入选中项或结果页。
 * 桌面的搜索下拉与手机的搜索层各用一份。
 */
export function useSearchSuggest() {
  const router = useRouter()
  const shelf = useSearchShelf()

  /** 输入框里的文字。 */
  const text = ref('')
  const query = computed(() => Array.from(text.value.trim()).slice(0, MAX_QUERY).join(''))
  /** 预览正开着：关着的时候不发请求。 */
  const live = ref(false)
  const result = shallowRef<Suggest | null>(null)
  /** result 是哪个搜索词的结果。输入比结果快时两者暂时不一样，高亮按这个词来。 */
  const answered = ref('')
  const failed = ref(false)
  const slow = ref(false)
  /** 方向键选中的是第几项；没有选中时是 -1。 */
  const active = ref(-1)

  let controller: AbortController | undefined
  let debounce: ReturnType<typeof setTimeout> | undefined
  let slowTimer: ReturnType<typeof setTimeout> | undefined
  /** 下一次变化等多久再查；点筹码填进来的词不用等。 */
  let delay = DEBOUNCE_MS

  function cancel(): void {
    controller?.abort()
    controller = undefined
    clearTimeout(debounce)
    clearTimeout(slowTimer)
  }

  async function ask(q: string): Promise<void> {
    const current = new AbortController()
    controller = current
    try {
      const data = await fetchSuggest(q, current.signal)
      if (current.signal.aborted) return
      result.value = data
      failed.value = false
    } catch {
      if (current.signal.aborted) return
      result.value = null
      failed.value = true
    }
    answered.value = q
    slow.value = false
    clearTimeout(slowTimer)
  }

  function schedule(wait: number): void {
    cancel()
    active.value = -1
    slow.value = false
    const q = query.value
    if (!q) {
      result.value = null
      answered.value = ''
      failed.value = false
      return
    }
    if (!live.value || (q === answered.value && !failed.value)) return
    slowTimer = setTimeout(() => {
      slow.value = true
    }, SLOW_MS)
    debounce = setTimeout(() => void ask(q), wait)
  }

  watch(query, () => {
    schedule(delay)
    delay = DEBOUNCE_MS
  })

  const state = computed<SuggestState>(() => {
    if (!query.value) return 'idle'
    if (failed.value) return 'error'
    const data = result.value
    if (!data) return slow.value ? 'wait' : 'idle'
    return data.items.length || data.people.length ? 'results' : 'none'
  })

  const options = computed<SuggestOption[]>(() => {
    const data = result.value
    if (state.value !== 'results' || !data) return []
    const list: SuggestOption[] = [
      ...data.items.map((item): SuggestOption => ({ kind: 'item', item, to: `/item/${item.id}` })),
      ...data.people.map((person): SuggestOption => ({
        kind: 'person',
        person,
        to: resultsRoute(person.name),
      })),
    ]
    if (data.total > 0) list.push({ kind: 'all', to: resultsRoute(answered.value) })
    return list
  })

  /** 打开预览：取"大家在搜"，输入框里已经有字的话马上查。 */
  function activate(): void {
    if (live.value) return
    live.value = true
    shelf.refreshTrending()
    schedule(0)
  }

  function deactivate(): void {
    live.value = false
    cancel()
    active.value = -1
    slow.value = false
  }

  /** 方向键：在结果间循环移动。 */
  function move(step: 1 | -1): void {
    const count = options.value.length
    if (!count) return
    if (active.value < 0) active.value = step > 0 ? 0 : count - 1
    else active.value = (active.value + step + count) % count
  }

  /** 进入某一项之前要做的事：记进最近搜索；点进影片的另外记一次点击。 */
  function pick(option: SuggestOption): void {
    if (option.kind === 'person') {
      shelf.remember(option.person.name)
      return
    }
    shelf.remember(answered.value)
    if (option.kind === 'item') reportHit(option.item.id)
  }

  /** 回车：有选中项就进入它，否则去结果页。没有可做的事时返回 false。 */
  function submit(): boolean {
    const option = options.value[active.value]
    if (option) {
      pick(option)
      void router.push(option.to)
      return true
    }
    const q = query.value
    if (!q) return false
    shelf.remember(q)
    void router.push(resultsRoute(q))
    return true
  }

  /** 把一个词填进输入框并马上查（点"最近搜索""大家在搜"里的筹码）。 */
  function fill(value: string): void {
    if (value.trim() !== query.value) delay = 0
    text.value = value
  }

  if (getCurrentScope()) onScopeDispose(cancel)

  return {
    text,
    query,
    answered,
    result,
    state,
    options,
    active,
    recent: shelf.recent,
    trending: shelf.trending,
    activate,
    deactivate,
    move,
    pick,
    submit,
    fill,
    forget: shelf.forget,
  }
}
