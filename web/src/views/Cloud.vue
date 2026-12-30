<template>
  <div class="cloud-layout">
    <!-- 左侧：文件夹树 -->
    <FolderTreePanel ref="treeRef" :data="treeData" @select="enterFolder" @add="openAdd(null)" />

    <!-- 右侧：当前文件夹内容 -->
    <main class="content-panel">
      <div class="toolbar">
        <div class="toolbar-left">
          <FolderBreadcrumbs :crumbs="breadcrumbs" @navigate="enterFolder" />
          <!-- 云端列表是滚动加载，总数只能用后端给的 total（不是已加载条数） -->
          <span class="total-hint">共 {{ total }} 条</span>
        </div>

        <div class="toolbar-actions">
          <el-select v-model="dirFilter" placeholder="类型" clearable size="default" style="width: 110px">
            <el-option :value="true" label="文件夹" />
            <el-option :value="false" label="文件" />
          </el-select>

          <el-input
            v-model="search"
            placeholder="搜索名字或描述…"
            clearable
            size="default"
            class="search-input"
          />

          <el-button :loading="checkingAll" size="default" @click="runCheckAll">巡检路径</el-button>
          <el-button type="primary" size="default" @click="openAdd(currentFolder)">+ 新增</el-button>
        </div>
      </div>

      <EntryTable
        ref="tableRef"
        :rows="items"
        :loading="loading"
        :loading-more="loadingMore"
        :total="total"
        :has-more="hasMore"
        :empty-text="emptyText"
        :checking-id="checkingId"
        @load-more="loadMore"
        @row-dblclick="onRowDblclick"
        @edit="openEdit"
        @delete="handleDelete"
        @check="runCheckOne"
        @browse="openBrowser"
        @copy-path="copyPath"
        @reveal="revealPath"
      />
    </main>

    <!-- 新增/编辑弹窗 -->
    <EntryDialog
      v-model="dialogVisible"
      :mode="dialogMode"
      :entry="editingEntry"
      :default-parent-id="defaultParentId"
      :folder-options="folderOpts"
      @submit="onDialogSubmit"
    />

    <!-- 目录浏览器（步骤4）：从台账路径只读浏览本地目录 -->
    <DirBrowser v-model="browserVisible" :path="browserPath" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import FolderTreePanel from '../components/cloud/FolderTreePanel.vue'
import FolderBreadcrumbs from '../components/cloud/FolderBreadcrumbs.vue'
import EntryTable from '../components/cloud/EntryTable.vue'
import EntryDialog from '../components/cloud/EntryDialog.vue'
import DirBrowser from '../components/DirBrowser.vue'
import { useEntries } from '../composables/useEntries'
import { useFolderTree } from '../composables/useFolderTree'
import { useCloudNavigation } from '../composables/useCloudNavigation'
import { useCloudDialog } from '../composables/useCloudDialog'
import { useCloudPathActions } from '../composables/useCloudPathActions'
import { useCloudPathCheck } from '../composables/useCloudPathCheck'
import { canBrowsePath } from '../utils/paths'
import type { Entry } from '../api'

// ── 数据与派生（全部逻辑在 composable 里，本组件只做编排）──
// 列表：分页累积（滚动加载）；文件夹树：单独拉全部文件夹（量小）
const { items, total, loading, loadingMore, hasMore, query, load, loadMore, reload, save, remove } = useEntries()
const { treeData, loadFolders, countDescendants, folderOptions, findFolder } = useFolderTree()

const tableRef = ref<InstanceType<typeof EntryTable> | null>(null)
const treeRef = ref<InstanceType<typeof FolderTreePanel> | null>(null)

onMounted(() => {
  load(true)
  loadFolders()
})

// ── 当前文件夹与树高亮、面包屑、搜索/类型过滤 ──
const { currentFolder, breadcrumbs, search, dirFilter, emptyText, enterFolder } = useCloudNavigation({
  query,
  load,
  findFolder,
  scrollToTop: () => tableRef.value?.scrollToTop(),
  setCurrentKey: (id) => treeRef.value?.setCurrentKey(id),
})

// ── 新增/编辑弹窗与删除 ──
const {
  dialogVisible, dialogMode, editingEntry, defaultParentId, folderOpts,
  openAdd, openEdit, onDialogSubmit, handleDelete,
} = useCloudDialog({
  save,
  remove,
  loadFolders,
  countDescendants,
  folderOptions,
  enterFolder,
  isCurrentFolder: (id) => currentFolder.value === id,
})

// ── 目录浏览器与路径复制/定位 ──
const { browserVisible, browserPath, openBrowser, copyPath, revealPath } = useCloudPathActions()

// ── 路径巡检 ──
const { checkingAll, checkingId, runCheckAll, runCheckOne } = useCloudPathCheck({ reload })

// ── 双击行：文件夹 → 进入；文件 → 能浏览的直接打开所在目录，虚拟路径只提示（复制/跳转是步骤5）──
function onRowDblclick(row: Entry) {
  if (row.isDir) {
    enterFolder(row.id)
    return
  }
  const browsable = (row.paths || []).find((p) => canBrowsePath(p.type, p.path))
  if (browsable) {
    openBrowser(browsable.path)
    return
  }
  if (row.paths?.length) {
    ElMessage.info('虚拟路径暂不支持双击打开，可点路径芯片复制')
  } else {
    ElMessage.warning('这条没有路径，无法打开')
  }
}
</script>

<style scoped>
.cloud-layout {
  display: flex;
  gap: 16px;
  height: 100%;
}
/* 右栏做成纵向 flex：工具栏固定，列表自己滚动（固定高度交给 entry-scroll） */
.content-panel {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.toolbar {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
  flex-wrap: wrap;
  gap: 12px;
}
.toolbar-left {
  display: flex;
  align-items: center;
  gap: 12px;
}
.total-hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.search-input { width: 180px; }
</style>
