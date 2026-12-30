import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { driveOf, parentOf } from '../utils/paths'
import { useDriveStatus } from './useDriveStatus'

// 目录浏览器 + 步骤5 路径复制/定位。
// 复制：优先 Clipboard API（127.0.0.1 属安全上下文），失败降级 textarea + execCommand。
// 剪贴板这类浏览器副作用留在页面层（此处由页面调用），表格组件只抛 copy-path 事件。
export function useCloudPathActions() {
  // ── 目录浏览器（步骤4）：从台账路径只读浏览本地目录 ──
  const browserVisible = ref(false)
  const browserPath = ref('')

  // 盘符在线状态（只读缓存，用于「盘符离线，无法定位」的提示）
  const { onlineOf } = useDriveStatus()

  function openBrowser(path: string) {
    browserPath.value = path
    browserVisible.value = true
  }

  async function writeClipboard(text: string): Promise<boolean> {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text)
        return true
      }
    } catch {
      // 无权限 / 非安全上下文：落到下面的降级方案
    }
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.top = '-1000px'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(ta)
      return ok
    } catch {
      return false
    }
  }

  async function copyPath(path: string) {
    const text = (path || '').trim()
    if (!text) return
    if (await writeClipboard(text)) ElMessage.success('已复制路径')
    else ElMessage.warning('复制失败，请手动选择路径复制')
  }

  // 定位：打开文件所在目录（盘符离线也照开，DirBrowser 自己会显示后端返回的错误文案）
  function revealPath(path: string) {
    const p = (path || '').trim()
    if (!p) return
    const drive = driveOf(p)
    if (drive && onlineOf(drive) === false) ElMessage.warning('盘符离线，无法定位')
    openBrowser(parentOf(p))
  }

  return { browserVisible, browserPath, openBrowser, copyPath, revealPath }
}
