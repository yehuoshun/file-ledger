import { computed, reactive, ref } from 'vue'
import { getConfig, updateConfig, type Config, type ConfigPatch } from '../api'

// 设置页「基本设置」的数据源：加载 / 回填 / 脏检查 / 保存（部分更新）。
// 页面只做编排：进页面调 load()，点保存调 save()，用 canSave / error / saveError 控制界面。
// 约定：
//   - 数据库密码永不回显：表单里只有「新密码」输入框，留空 = 不修改；
//   - 只提交真正改过的字段（PUT 是部分更新，避免把没动的值写回文件）；
//   - port / database 段改了要重启进程才生效（后端 restartRequired 声明），保存后置 restartPending。

export interface ConfigForm {
  port: number | undefined
  defaultDrive: string
  thumbCache: string
  dbHost: string
  dbPort: number | undefined
  dbUser: string
  dbPassword: string
  dbName: string
}

function emptyForm(): ConfigForm {
  return {
    port: undefined,
    defaultDrive: '',
    thumbCache: '',
    dbHost: '',
    dbPort: undefined,
    dbUser: '',
    dbPassword: '',
    dbName: '',
  }
}

function readError(e: unknown, fallback: string): string {
  const msg = (e as { message?: string } | null)?.message
  return msg || fallback
}

// 与后端校验口径一致：挂载盘符形如 Z:
const DRIVE_RE = /^[A-Za-z]:$/

export function useConfig() {
  // 最近一次成功读到/保存后的配置：脏检查与「重置」的基准
  const current = ref<Config | null>(null)
  const form = reactive<ConfigForm>(emptyForm())
  const loading = ref(false)
  const saving = ref(false)
  const loaded = ref(false)
  const error = ref<string | null>(null) // 加载失败（整页错误态）
  const saveError = ref<string | null>(null) // 保存失败（表单内提示）
  const hasPassword = ref(false)
  const restartRequired = ref<string[]>([])
  const restartPending = ref(false) // 本次保存改了需要重启的字段

  // 用后端返回的配置回填表单（密码输入框永远清空：只写不读）
  function fill(c: Config) {
    form.port = c.port
    form.defaultDrive = c.default_drive
    form.thumbCache = c.thumb_cache
    form.dbHost = c.database.host
    form.dbPort = c.database.port
    form.dbUser = c.database.user
    form.dbName = c.database.dbname
    form.dbPassword = ''
    hasPassword.value = c.database.hasPassword
  }

  // 组装部分更新请求：只放真正改过的字段；密码非空才带（空 = 不改）
  function buildPatch(): ConfigPatch | null {
    const base = current.value
    if (!base) return null
    const patch: ConfigPatch = {}
    if (form.port !== base.port) patch.port = form.port
    if (form.defaultDrive.trim() !== base.default_drive) patch.default_drive = form.defaultDrive.trim()
    if (form.thumbCache.trim() !== base.thumb_cache) patch.thumb_cache = form.thumbCache.trim()
    const db: NonNullable<ConfigPatch['database']> = {}
    if (form.dbHost.trim() !== base.database.host) db.host = form.dbHost.trim()
    if (form.dbPort !== base.database.port) db.port = form.dbPort
    if (form.dbUser.trim() !== base.database.user) db.user = form.dbUser.trim()
    if (form.dbName.trim() !== base.database.dbname) db.dbname = form.dbName.trim()
    if (form.dbPassword !== '') db.password = form.dbPassword
    if (Object.keys(db).length) patch.database = db
    return patch
  }

  const patch = computed(() => buildPatch())
  const dirty = computed(() => {
    const p = patch.value
    return !!p && Object.keys(p).length > 0
  })

  // 提交前的本地校验（后端仍会校验，这里先给即时反馈）
  const validationError = computed<string | null>(() => {
    if (form.port === undefined || form.port < 1 || form.port > 65535) return '监听端口需在 1..65535 之间'
    if (form.dbPort === undefined || form.dbPort < 1 || form.dbPort > 65535) return '数据库端口需在 1..65535 之间'
    if (!DRIVE_RE.test(form.defaultDrive.trim())) return '挂载盘符应为 X: 形式（如 Z:）'
    if (!form.dbHost.trim()) return '数据库主机不能为空'
    if (!form.dbUser.trim()) return '数据库用户名不能为空'
    if (!form.dbName.trim()) return '数据库名不能为空'
    return null
  })

  const canSave = computed(
    () => loaded.value && !loading.value && !saving.value && dirty.value && !validationError.value,
  )

  // 某个字段改了是否要重启（后端 restartRequired 声明）
  function needsRestart(field: 'port' | 'database'): boolean {
    return restartRequired.value.includes(field)
  }

  async function load(): Promise<void> {
    loading.value = true
    error.value = null
    try {
      const c = await getConfig()
      current.value = c
      restartRequired.value = c.restartRequired ?? []
      fill(c)
      loaded.value = true
    } catch (e) {
      error.value = readError(e, '加载配置失败')
      loaded.value = false
    } finally {
      loading.value = false
    }
  }

  async function save(): Promise<boolean> {
    if (!canSave.value) return false
    const p = patch.value
    if (!p) return false
    saving.value = true
    saveError.value = null
    try {
      const updated = await updateConfig(p)
      // 重启提示以后端实际改动为准（restartPending）：只改密码/盘符等不再误报
      restartPending.value = (updated.restartPending ?? []).length > 0
      current.value = updated
      restartRequired.value = updated.restartRequired ?? []
      fill(updated)
      return true
    } catch (e) {
      saveError.value = readError(e, '保存配置失败')
      return false
    } finally {
      saving.value = false
    }
  }

  // 放弃改动：回到最近一次成功读到/保存后的值
  function discard(): void {
    if (current.value) fill(current.value)
    saveError.value = null
  }

  function dismissRestart(): void {
    restartPending.value = false
  }

  return {
    form,
    current,
    loading,
    saving,
    loaded,
    error,
    saveError,
    hasPassword,
    restartRequired,
    restartPending,
    dirty,
    validationError,
    canSave,
    needsRestart,
    load,
    save,
    discard,
    dismissRestart,
  }
}
