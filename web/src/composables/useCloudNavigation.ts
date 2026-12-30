import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import type { EntryQueryState, useEntries } from './useEntries'
import type { useFolderTree } from './useFolderTree'

// Cloud 页面的导航与列表过滤：当前文件夹、树高亮、面包屑、搜索与类型过滤。
// 回第一屏：列表回到顶部 + 重新拉第一屏（切文件夹/改搜索/改类型过滤都走这里）。
interface Deps {
  query: EntryQueryState
  load: ReturnType<typeof useEntries>['load']
  findFolder: ReturnType<typeof useFolderTree>['findFolder']
  scrollToTop: () => void
  setCurrentKey: (id: string | null) => void
}

export function useCloudNavigation({ query, load, findFolder, scrollToTop, setCurrentKey }: Deps) {
  const currentFolder = ref<string | null>(null)

  function resetList() {
    scrollToTop()
    load(true)
  }

  // 进入某个文件夹（Windows 语义：双击文件夹 = 进入）；id 为 null 表示回到顶层
  function enterFolder(id: string | null) {
    currentFolder.value = id
    query.parentId = id
    nextTick(() => setCurrentKey(id))
    resetList()
  }

  // ── 面包屑：从 folders 按 parentId 上溯（列表已分页，不能再从当前页取父级）──
  const breadcrumbs = computed(() => {
    const chain: { id: string | null; label: string }[] = [{ id: null, label: '虚拟网盘' }]
    if (!currentFolder.value) return chain
    const stack: { id: string; label: string }[] = []
    let cur = findFolder(currentFolder.value)
    while (cur) {
      stack.unshift({ id: cur.id, label: cur.alias })
      cur = cur.parentId ? findFolder(cur.parentId) : undefined
    }
    return chain.concat(stack)
  })

  // ── 右侧列表：搜索词与类型过滤（都走后端，改了就回第一屏）──
  const search = ref('')
  const dirFilter = ref<boolean | null>(null)

  const SEARCH_DEBOUNCE = 300
  let searchTimer: ReturnType<typeof setTimeout> | undefined

  watch(search, () => {
    if (searchTimer !== undefined) clearTimeout(searchTimer)
    searchTimer = setTimeout(() => {
      searchTimer = undefined
      query.q = search.value.trim()
      resetList()
    }, SEARCH_DEBOUNCE)
  })

  watch(dirFilter, () => {
    query.isDir = dirFilter.value
    resetList()
  })

  onUnmounted(() => {
    if (searchTimer !== undefined) clearTimeout(searchTimer)
  })

  const emptyText = computed(() =>
    search.value.trim() || dirFilter.value !== null
      ? '没有匹配的条目'
      : '空文件夹，点右上角「+ 新增」添加条目',
  )

  return { currentFolder, breadcrumbs, search, dirFilter, emptyText, enterFolder }
}
