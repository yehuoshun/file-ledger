import { computed, ref } from 'vue'
import { listEntries, listFolders, listTags, type Entry } from '../api'
import { driveOf } from '../utils/paths'
import { useDriveStatus } from './useDriveStatus'
import { useTags } from './useTags'

// 首页仪表盘的数据源：统计卡片 + 最近条目 + 盘符状态。
// 盘符探测与标签配色都复用既有模块级缓存（useDriveStatus / useTags），这里不重复写逻辑。
//
// 口径说明（同步写在 doc/05）：
//   1. 「总条目数」不是单个 listEntries({limit:1}).total：parent_id 为空只表示顶层（IS NULL），
//      所以顶层 + 每个文件夹各取一次 total 再求和，才是全部条目数（total 与 limit 无关，limit=1 只为省流量）。
//   2. 「最近条目」是前端近似：后端还没有 sort 参数，只能取顶层第一页（≤200 条，
//      后端排序是文件夹优先 + 别名），再在前端按 updatedAt 倒序取前 8 条。
//      超过一页的旧条目不会出现在这里，也不保证全局最新；后端加 sort 参数后改成服务端排序。

// 最近条目展示条数
export const RECENT_LIMIT = 8
// 最近条目取第一页的条数（后端 limit 上限 200）
export const RECENT_PAGE = 200

export interface DriveItem {
  drive: string
  online: boolean | undefined // undefined = 还没探测到（探测中 / 失败），界面显示「未知」
  reason: string
}

function updatedMs(e: Entry): number {
  const t = e.updatedAt ? Date.parse(e.updatedAt) : NaN
  return Number.isNaN(t) ? 0 : t
}

// 更新时间展示：一周内给相对时间，更早给具体日期（仪表盘只做一眼扫过）
export function formatUpdatedAt(iso?: string): string {
  if (!iso) return '--'
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const diff = Date.now() - t
  if (diff < 60_000) return '刚刚'
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`
  if (diff < 7 * 86_400_000) return `${Math.floor(diff / 86_400_000)} 天前`
  const d = new Date(t)
  const p2 = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}`
}

export function useDashboardStats() {
  const { ensureDrives, infoOf } = useDriveStatus()
  const { colorOf, ensureColors } = useTags()

  const loading = ref(false)
  const loaded = ref(false)
  const error = ref<string | null>(null)

  const totalEntries = ref(0)
  const totalFolders = ref(0)
  const totalTags = ref(0)

  const drives = ref<string[]>([])
  const recent = ref<Entry[]>([])

  // 同步读盘符缓存：undefined = 未知。缓存是模块级 ref，探测完成后 computed 自动重算。
  function stateOf(drive: string): { online: boolean | undefined; reason: string } {
    const s = infoOf(drive)
    return { online: s ? s.online : undefined, reason: s?.reason ?? '' }
  }

  const driveItems = computed<DriveItem[]>(() =>
    drives.value.map((drive) => ({ drive, ...stateOf(drive) })),
  )
  const onlineDrives = computed(() => driveItems.value.filter((d) => d.online === true).length)

  // 从条目 paths 汇总盘符：虚拟路径（ali:… / https:…）没有盘符概念，只认 local/mount 的盘符绝对路径。
  // 文件夹的轻量列表不含 paths，所以只能从条目汇总；一个都没有就返回空（界面显示空态，不报错）。
  function collectDrives(entries: Entry[]): string[] {
    const set = new Set<string>()
    for (const e of entries) {
      for (const p of e.paths || []) {
        if (p.type === 'virtual') continue
        const d = driveOf(p.path)
        if (d) set.add(d)
      }
    }
    return [...set].sort()
  }

  async function load(): Promise<void> {
    loading.value = true
    error.value = null
    try {
      // 文件夹全集（轻量扁平列表）：文件夹数统计 + 「总条目数」的父节点来源
      const folderPage = await listFolders()
      const folders = folderPage.items ?? []
      totalFolders.value = folderPage.total ?? folders.length

      // 顶层 + 每个文件夹各取一次 total（limit=1 不拉数据），并发打
      const parents: (string | null)[] = [null, ...folders.map((f) => f.id)]
      const [entryPages, tagPage, recentPage] = await Promise.all([
        Promise.all(parents.map((parentId) => listEntries({ parentId, limit: 1 }))),
        listTags({ limit: 1 }),
        listEntries({ limit: RECENT_PAGE }),
      ])
      totalEntries.value = entryPages.reduce((n, p) => n + (p.total ?? 0), 0)
      totalTags.value = tagPage.total ?? 0

      // 最近条目：前端按 updatedAt 倒序近似（见文件头口径说明）
      const items = recentPage.items ?? []
      recent.value = items
        .slice()
        .sort((a, b) => updatedMs(b) - updatedMs(a))
        .slice(0, RECENT_LIMIT)

      // 标签配色：只补最近条目上出现过的名字（模块级缓存，列表页共享同一份）
      const names: string[] = []
      for (const e of recent.value) {
        for (const t of e.tags || []) names.push(t)
      }
      ensureColors(names)

      // 盘符批量探测：交给 useDriveStatus（失败静默为「未知」，不打断仪表盘）
      drives.value = collectDrives(items)
      await ensureDrives(drives.value)

      loaded.value = true
    } catch (e) {
      error.value = (e as { message?: string } | null)?.message || '加载仪表盘失败'
    } finally {
      loading.value = false
    }
  }

  return {
    loading,
    loaded,
    error,
    totalEntries,
    totalFolders,
    totalTags,
    drives,
    driveItems,
    onlineDrives,
    recent,
    colorOf,
    load,
  }
}
