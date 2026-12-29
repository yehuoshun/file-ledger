// 路径巡检状态文案与 el-tag 配色（与后端 internal/registry/model.go 常量对齐）
import type { CheckStatus, PathCheckStatus } from '../api'

// '' = 还没巡检过（条目新建/路径刚改过）
export const CHECK_STATUS_LABEL: Record<CheckStatus | '', string> = {
  '': '未巡检',
  ok: '存在',
  partial: '部分缺失',
  missing: '缺失',
  offline: '离线',
  unverified: '未核对',
}

export const CHECK_STATUS_TAG: Record<CheckStatus | '', 'success' | 'warning' | 'danger' | 'info'> = {
  '': 'info',
  ok: 'success',
  partial: 'warning',
  missing: 'danger',
  offline: 'warning',
  unverified: 'info',
}

export const PATH_CHECK_LABEL: Record<PathCheckStatus, string> = {
  ok: '存在',
  missing: '缺失',
  offline: '离线',
  unverified: '未核对',
  error: '访问异常',
}
