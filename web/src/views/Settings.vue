<template>
  <div class="settings-page">
    <h2 class="page-title">基本设置</h2>

    <!-- 加载中 -->
    <div v-if="loading && !loaded" class="state-block">
      <el-skeleton :rows="6" animated />
    </div>

    <!-- 加载失败：错误态 + 重试，不静默 -->
    <div v-else-if="error && !loaded" class="state-block">
      <el-alert type="error" :closable="false" show-icon title="加载配置失败">
        <div class="alert-text">{{ error }}</div>
        <div class="alert-hint">请确认后端服务已启动，然后点「重试」。</div>
      </el-alert>
      <div class="state-actions">
        <el-button type="primary" :loading="loading" @click="load">重试</el-button>
      </div>
    </div>

    <template v-else>
      <!-- 保存成功但改了需要重启的字段 -->
      <el-alert
        v-if="restartPending"
        type="warning"
        show-icon
        class="form-alert"
        title="已保存，部分改动重启后生效"
        @close="dismissRestart"
      >
        监听端口与数据库连接在启动时读取，请重启 file-ledger 后生效。
      </el-alert>

      <!-- 保存失败：展示后端文案 -->
      <el-alert
        v-if="saveError"
        type="error"
        :closable="false"
        show-icon
        class="form-alert"
        title="保存失败"
      >
        <div class="alert-text">{{ saveError }}</div>
      </el-alert>

      <el-form label-width="120px" class="settings-form" @submit.prevent>
        <el-form-item label="监听端口">
          <el-input-number v-model="form.port" :min="1" :max="65535" :step="1" controls-position="right" style="width: 200px" />
          <span v-if="needsRestart('port')" class="form-hint">重启后生效</span>
        </el-form-item>

        <el-form-item label="挂载盘符">
          <el-input v-model="form.defaultDrive" placeholder="Z:" style="width: 200px" />
          <span class="form-hint">mount 类型默认盘符（X: 形式）</span>
        </el-form-item>

        <el-form-item label="缩略图缓存">
          <el-input v-model="form.thumbCache" placeholder="data/thumbs" style="width: 280px" />
          <span class="form-hint">缩略图缓存目录（相对 exe 目录）</span>
        </el-form-item>

        <el-divider content-position="left">数据库（PostgreSQL）</el-divider>

        <el-form-item label="主机">
          <el-input v-model="form.dbHost" placeholder="127.0.0.1" style="width: 200px" />
        </el-form-item>

        <el-form-item label="端口">
          <el-input-number v-model="form.dbPort" :min="1" :max="65535" :step="1" controls-position="right" style="width: 200px" />
          <span v-if="needsRestart('database')" class="form-hint">重启后生效</span>
        </el-form-item>

        <el-form-item label="用户名">
          <el-input v-model="form.dbUser" placeholder="postgres" style="width: 200px" />
        </el-form-item>

        <el-form-item label="密码">
          <el-input
            v-model="form.dbPassword"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="hasPassword ? '留空表示不修改' : '未设置密码，填写新密码'"
            style="width: 280px"
          />
          <span class="form-hint">{{ hasPassword ? '已设置密码（不回显），留空表示不修改' : '当前未设置密码' }}</span>
        </el-form-item>

        <el-form-item label="数据库名">
          <el-input v-model="form.dbName" placeholder="file_ledger" style="width: 200px" />
        </el-form-item>

        <el-form-item>
          <el-button type="primary" :loading="saving" :disabled="!canSave" @click="onSave">保存设置</el-button>
          <el-button :disabled="!dirty || saving" @click="discard">放弃改动</el-button>
          <span v-if="validationError" class="form-hint form-hint--error">{{ validationError }}</span>
          <span v-else-if="!dirty" class="form-hint">无改动</span>
        </el-form-item>
      </el-form>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { useConfig } from '../composables/useConfig'

// 基本设置页：只做编排，取数/校验/保存全在 useConfig
const {
  form,
  loading,
  saving,
  loaded,
  error,
  saveError,
  hasPassword,
  restartPending,
  dirty,
  validationError,
  canSave,
  needsRestart,
  load,
  save,
  discard,
  dismissRestart,
} = useConfig()

onMounted(load)

async function onSave() {
  const ok = await save()
  if (ok) ElMessage.success('设置已保存')
  else if (saveError.value) ElMessage.error(saveError.value)
}
</script>

<style scoped>
.settings-page {
  max-width: 880px;
}
.page-title {
  font-size: 18px;
  font-weight: 600;
  margin-bottom: 24px;
}
.settings-form {
  background: var(--el-bg-color);
}
.form-hint {
  margin-left: 8px;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}
.form-hint--error {
  color: var(--el-color-danger);
}
.form-alert {
  margin-bottom: 16px;
}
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
