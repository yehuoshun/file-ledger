<template>
  <span v-for="t in tags" :key="t" class="tag-chip colored" :style="tagStyle(t)">{{ t }}</span>
  <span v-if="!tags?.length" class="muted">--</span>
</template>

<script setup lang="ts">
import { watch } from 'vue'
import { useTags } from '../../composables/useTags'

const props = defineProps<{
  tags?: string[]
}>()

// 标签颜色不预加载整本字典（可能上千条）：只把表格里出现过的标签名按需批量取一次，
// 缓存是模块级单例，多次渲染/多组件共享；取到前先渲染兜底灰。
const { colorOf, ensureColors } = useTags()

watch(
  () => props.tags,
  (tags) => {
    const names: string[] = []
    for (const t of tags || []) names.push(t)
    ensureColors(names)
  },
  { immediate: true },
)

function tagStyle(name: string) {
  const c = colorOf(name)
  return { background: c.bg, color: c.fg }
}
</script>

<style scoped>
.tag-chip { margin-right: 4px; display: inline-block; }
.tag-chip.colored { padding: 1px 6px; border-radius: 3px; font-size: 12px; margin-right: 4px; }
.muted { color: var(--el-text-color-placeholder); font-size: 12px; }
</style>
