<template>
  <div class="dashboard-page">
    <h2 class="page-title">仪表盘</h2>

    <!-- 首次加载：骨架屏 -->
    <div v-if="loading && !loaded" class="state-block">
      <el-skeleton :rows="8" animated />
    </div>

    <!-- 加载失败：错误态 + 重试，不静默 -->
    <div v-else-if="error && !loaded" class="state-block">
      <el-alert type="error" :closable="false" show-icon title="加载仪表盘失败">
        <div class="alert-text">{{ error }}</div>
        <div class="alert-hint">请确认后端服务已启动，然后点「重试」。</div>
      </el-alert>
      <div class="state-actions">
        <el-button type="primary" :loading="loading" @click="load">重试</el-button>
      </div>
    </div>

    <template v-else>
      <!-- 统计卡片 -->
      <el-row :gutter="16" class="stat-row">
        <el-col :xs="12" :sm="12" :md="6">
          <el-card shadow="hover" class="stat-card">
            <div class="stat-label">总条目数</div>
            <div class="stat-value">{{ totalEntries }}</div>
          </el-card>
        </el-col>
        <el-col :xs="12" :sm="12" :md="6">
          <el-card shadow="hover" class="stat-card">
            <div class="stat-label">文件夹数</div>
            <div class="stat-value">{{ totalFolders }}</div>
          </el-card>
        </el-col>
        <el-col :xs="12" :sm="12" :md="6">
          <el-card shadow="hover" class="stat-card">
            <div class="stat-label">标签数</div>
            <div class="stat-value">{{ totalTags }}</div>
          </el-card>
        </el-col>
        <el-col :xs="12" :sm="12" :md="6">
          <el-card shadow="hover" class="stat-card">
            <div class="stat-label">在线盘符</div>
            <div class="stat-value">
              {{ onlineDrives }}<span class="stat-sub">/ {{ driveItems.length }}</span>
            </div>
          </el-card>
        </el-col>
      </el-row>

      <el-row :gutter="16">
        <!-- 最近条目 -->
        <el-col :md="15" :sm="24">
          <el-card shadow="never" class="panel-card">
            <template #header>
              <div class="panel-header">
                <span>最近条目</span>
                <el-button link type="primary" @click="goCloud">查看全部</el-button>
              </div>
            </template>

            <el-empty v-if="!recent.length" description="还没有条目，去虚拟网盘新增一条" :image-size="72">
              <el-button type="primary" @click="goCloud">去虚拟网盘</el-button>
            </el-empty>

            <ul v-else class="recent-list">
              <li v-for="e in recent" :key="e.id" class="recent-item" @click="goCloud">
                <div class="recent-main">
                  <span class="recent-name">{{ e.isDir ? '📁' : '📄' }} {{ e.alias }}</span>
                  <span class="recent-tags">
                    <span
                      v-for="t in e.tags"
                      :key="t"
                      class="tag-chip"
                      :style="{ background: colorOf(t).bg, color: colorOf(t).fg }"
                    >{{ t }}</span>
                  </span>
                </div>
                <div class="recent-meta">
                  <el-tag size="small" :type="e.isDir ? 'success' : 'info'" effect="plain">
                    {{ e.isDir ? '文件夹' : '文件' }}
                  </el-tag>
                  <span class="muted">{{ formatUpdatedAt(e.updatedAt) }}</span>
                </div>
              </li>
            </ul>

            <!-- 前端近似口径：说清楚，别让人误以为是全局最新 -->
            <div v-if="recent.length" class="panel-note">
              「最近」按更新时间在前端排序，只覆盖第一页条目（最多 200 条），不保证全局最新。
            </div>
          </el-card>
        </el-col>

        <!-- 盘符状态 -->
        <el-col :md="9" :sm="24">
          <el-card shadow="never" class="panel-card">
            <template #header>
              <div class="panel-header">
                <span>盘符状态</span>
                <el-button link type="primary" :loading="loading" @click="load">刷新</el-button>
              </div>
            </template>

            <el-empty v-if="!driveItems.length" description="台账里还没有盘符路径" :image-size="72" />

            <ul v-else class="drive-list">
              <li v-for="d in driveItems" :key="d.drive" class="drive-item">
                <span class="drive-name">{{ d.drive }}</span>
                <span class="drive-state">
                  <span v-if="d.online === true" class="drive-dot online" />
                  <span v-else-if="d.online === false" class="drive-dot offline" />
                  <span v-else class="drive-dot unknown" />
                  <span v-if="d.online === true" class="state-text online-text">在线</span>
                  <span v-else-if="d.online === false" class="state-text offline-text" :title="d.reason">离线</span>
                  <span v-else class="state-text muted">未知</span>
                </span>
              </li>
            </ul>
          </el-card>
        </el-col>
      </el-row>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useDashboardStats, formatUpdatedAt } from '../composables/useDashboardStats'

// 首页仪表盘：只做编排，取数与派生在 useDashboardStats（盘符/标签复用模块级缓存）
const router = useRouter()

const {
  loading,
  loaded,
  error,
  totalEntries,
  totalFolders,
  totalTags,
  driveItems,
  onlineDrives,
  recent,
  colorOf,
  load,
} = useDashboardStats()

onMounted(load)

function goCloud() {
  router.push('/cloud')
}
</script>

<style scoped>
.dashboard-page {
  max-width: 1200px;
}
.page-title {
  font-size: 18px;
  font-weight: 600;
  margin-bottom: 24px;
}
.stat-row {
  margin-bottom: 16px;
}
.stat-card {
  margin-bottom: 16px;
}
.stat-label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  margin-bottom: 8px;
}
.stat-value {
  font-size: 26px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
}
.stat-sub {
  font-size: 14px;
  font-weight: 400;
  color: var(--el-text-color-placeholder);
  margin-left: 4px;
}
.panel-card {
  margin-bottom: 16px;
}
.panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}
.panel-note {
  margin-top: 12px;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}
.recent-list,
.drive-list {
  list-style: none;
  margin: 0;
  padding: 0;
}
.recent-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 8px;
  border-radius: 6px;
  cursor: pointer;
}
.recent-item:hover {
  background: var(--el-fill-color-light);
}
.recent-main {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.recent-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.recent-tags {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 4px;
}
.tag-chip {
  padding: 1px 6px;
  border-radius: 3px;
  font-size: 12px;
}
.recent-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}
.drive-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 8px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.drive-item:last-child {
  border-bottom: none;
}
.drive-name {
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}
.drive-state {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
/* 盘符状态点：绿=在线，红=离线，灰=未知（与 EntryTable 的徽标同一套色） */
.drive-dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.drive-dot.online { background: var(--el-color-success); }
.drive-dot.offline { background: var(--el-color-danger); }
.drive-dot.unknown { background: var(--el-color-info-light-5); }
.state-text { font-size: 13px; }
.online-text { color: var(--el-color-success); }
.offline-text { color: var(--el-color-danger); }
.muted { color: var(--el-text-color-placeholder); font-size: 12px; }
.alert-text {
  margin-top: 4px;
  white-space: pre-wrap;
}
.alert-hint {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.state-block {
  max-width: 720px;
}
.state-actions {
  margin-top: 16px;
}
</style>
