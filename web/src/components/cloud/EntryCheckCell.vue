<template>
  <span v-if="!row.paths?.length" class="muted">--</span>
  <span v-else-if="checkingId === row.id" class="muted">核对中…</span>
  <el-tooltip v-else placement="top" :show-after="200">
    <template #content>
      <div class="check-tip">
        <div v-for="(c, i) in row.pathChecks || []" :key="i">
          {{ pathCheckLabel(c.status) }} · {{ c.path }}
          <span v-if="c.reason">（{{ c.reason }}）</span>
        </div>
        <div v-if="row.checkedAt" class="check-tip-time">上次核对：{{ formatCheckedAt(row.checkedAt) }}</div>
        <div class="check-tip-time">点击徽标重新核对</div>
      </div>
    </template>
    <el-tag
      :type="checkTagType(row.checkStatus)"
      size="small"
      class="check-tag"
      @click.stop="onCheckClick(row)"
    >
      {{ checkLabel(row.checkStatus) }}
    </el-tag>
  </el-tooltip>
</template>

<script setup lang="ts">
import { CHECK_STATUS_LABEL, CHECK_STATUS_TAG, PATH_CHECK_LABEL } from '../../constants/checkStatus'
import type { CheckStatus, Entry, PathCheckStatus } from '../../api'

defineProps<{
  row: Entry
  checkingId?: string
}>()

const emit = defineEmits<{
  check: [Entry]
}>()

// ── 路径巡检状态（只展示 + 抛 check 事件，请求与提示在页面）──
function onCheckClick(row: Entry) {
  emit('check', row)
}

// el-table 的插槽 row 是 any，索引常量的地方收口成按字符串取值的函数
function checkLabel(status?: string): string {
  return CHECK_STATUS_LABEL[(status || '') as CheckStatus | ''] ?? '未巡检'
}

function checkTagType(status?: string): 'success' | 'warning' | 'danger' | 'info' {
  return CHECK_STATUS_TAG[(status || '') as CheckStatus | ''] ?? 'info'
}

function pathCheckLabel(status?: string): string {
  return PATH_CHECK_LABEL[(status || '') as PathCheckStatus] ?? status ?? '未知'
}

function formatCheckedAt(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('zh-CN', { hour12: false })
}
</script>

<style scoped>
.check-tag { cursor: pointer; }
.check-tip { line-height: 1.7; max-width: 520px; word-break: break-all; }
.check-tip-time { color: var(--el-color-info); font-size: 12px; }
.muted { color: var(--el-text-color-placeholder); font-size: 12px; }
</style>
