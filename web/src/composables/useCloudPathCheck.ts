import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { checkAllPaths, checkEntryPath, type CheckSummary, type Entry } from '../api'
import type { useEntries } from './useEntries'

// ── 路径巡检：核对台账路径是否还在（只读，不删条目、不动文件）──
interface Deps {
  reload: ReturnType<typeof useEntries>['reload']
}

export function useCloudPathCheck({ reload }: Deps) {
  const checkingAll = ref(false)
  const checkingId = ref('')

  function checkSummaryText(s: CheckSummary): string {
    const parts = [`已巡检 ${s.checked} 条`]
    const abnormal = s.partial + s.missing + s.offline
    if (s.ok) parts.push(`存在 ${s.ok}`)
    if (s.partial) parts.push(`部分缺失 ${s.partial}`)
    if (s.missing) parts.push(`缺失 ${s.missing}`)
    if (s.offline) parts.push(`离线 ${s.offline}`)
    if (s.unverified) parts.push(`未核对 ${s.unverified}`)
    if (abnormal > 0) parts.push('异常条目可点状态徽标查看详情')
    return parts.join('，')
  }

  async function runCheckAll() {
    if (checkingAll.value || checkingId.value) return
    checkingAll.value = true
    try {
      const s = await checkAllPaths()
      ElMessage.success(checkSummaryText(s))
      await reload()
    } catch (e: any) {
      ElMessage.error(e.message || '路径巡检失败')
    } finally {
      checkingAll.value = false
    }
  }

  async function runCheckOne(row: Entry) {
    if (checkingId.value || checkingAll.value) return
    checkingId.value = row.id
    try {
      const updated = await checkEntryPath(row.id)
      await reload()
      switch (updated.checkStatus) {
        case 'ok':
          ElMessage.success(`「${row.alias}」路径存在`)
          break
        case 'partial':
          ElMessage.warning(`「${row.alias}」部分路径缺失或离线`)
          break
        case 'missing':
          ElMessage.warning(`「${row.alias}」路径已缺失`)
          break
        case 'offline':
          ElMessage.warning(`「${row.alias}」盘符离线，暂时无法核对`)
          break
        case 'unverified':
          ElMessage.info(`「${row.alias}」只有虚拟路径，无法在本机核对`)
          break
        default:
          break
      }
    } catch (e: any) {
      ElMessage.error(e.message || '路径核对失败')
    } finally {
      checkingId.value = ''
    }
  }

  return { checkingAll, checkingId, runCheckAll, runCheckOne }
}
