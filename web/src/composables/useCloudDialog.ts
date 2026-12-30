import { computed, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { Entry, EntryForm } from '../api'
import type { useEntries } from './useEntries'
import type { useFolderTree } from './useFolderTree'

// Cloud 页面的新增/编辑弹窗与删除确认（增删改走 useEntries，树同步走 useFolderTree）
interface Deps {
  save: ReturnType<typeof useEntries>['save']
  remove: ReturnType<typeof useEntries>['remove']
  loadFolders: ReturnType<typeof useFolderTree>['loadFolders']
  countDescendants: ReturnType<typeof useFolderTree>['countDescendants']
  folderOptions: ReturnType<typeof useFolderTree>['folderOptions']
  enterFolder: (id: string | null) => void
  isCurrentFolder: (id: string) => boolean
}

export function useCloudDialog({
  save,
  remove,
  loadFolders,
  countDescendants,
  folderOptions,
  enterFolder,
  isCurrentFolder,
}: Deps) {
  // ── 新增/编辑弹窗 ──
  const dialogVisible = ref(false)
  const dialogMode = ref<'create' | 'edit'>('create')
  const editingEntry = ref<Entry | null>(null)
  const defaultParentId = ref<string | null>(null)

  // 所属文件夹下拉：编辑时排除自身与子孙，避免把文件夹挂进自己的子树
  const folderOpts = computed(() => folderOptions(editingEntry.value?.id ?? null))

  function openAdd(parent: string | null) {
    editingEntry.value = null
    defaultParentId.value = parent
    dialogMode.value = 'create'
    dialogVisible.value = true
  }

  function openEdit(entry: Entry) {
    editingEntry.value = entry
    defaultParentId.value = null
    dialogMode.value = 'edit'
    dialogVisible.value = true
  }

  async function onDialogSubmit(form: EntryForm) {
    const isEdit = !!editingEntry.value
    try {
      await save(editingEntry.value?.id ?? null, form)
      await loadFolders() // 可能新增/移动了文件夹，树要跟着变
      ElMessage.success(isEdit ? '已更新' : '已新增')
      dialogVisible.value = false
    } catch (e: any) {
      ElMessage.error(e.message || '保存失败')
    }
  }

  // ── 删除：文件夹级联删子（Windows 语义），确认框提示子孙文件夹数 ──
  async function handleDelete(row: Entry) {
    const extra = row.isDir ? countDescendants(row.id) : 0
    const tip = extra > 0 ? `，其下 ${extra} 个子文件夹会一起删除` : ''
    try {
      await ElMessageBox.confirm(`确定删除「${row.alias}」？${tip}`, '确认', { type: 'warning' })
      await remove(row.id)
      if (row.isDir) await loadFolders() // 删了文件夹，树要重算
      ElMessage.success('已删除')
      if (isCurrentFolder(row.id)) enterFolder(null)
    } catch (e: any) {
      if (e === 'cancel' || e === 'close') return // 用户取消
      ElMessage.error(e.message || '删除失败')
    }
  }

  return {
    dialogVisible,
    dialogMode,
    editingEntry,
    defaultParentId,
    folderOpts,
    openAdd,
    openEdit,
    onDialogSubmit,
    handleDelete,
  }
}
