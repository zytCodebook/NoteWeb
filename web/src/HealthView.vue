<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElButton, ElTag } from 'element-plus'
import 'element-plus/es/components/button/style/css'
import 'element-plus/es/components/tag/style/css'
import 'element-plus/theme-chalk/dark/css-vars.css'

interface Health {
  status: 'ok' | 'degraded'
  db: 'up' | 'down'
  schema: 'current' | 'pending'
  reasons: string[]
  guidance?: string
}

const labels: Record<string, string> = {
  db_unavailable: 'MySQL 暂不可用。请检查本地数据库连接。',
  schema_unavailable: '无法读取迁移记录。请检查数据库权限。',
  schema_unapplied: '尚未迁移。请手动运行 devknowledge migrate up。',
  schema_behind: '数据库版本落后。请手动运行 devknowledge migrate up。',
  schema_dirty: '上次迁移失败。请检查迁移记录，再决定修复或重建索引。',
  schema_ahead: '数据库版本超出支持范围。请使用与其兼容的程序版本。',
}

const health = ref<Health>()
const loading = ref(false)
const error = ref(false)
const statusText = computed(() => {
  if (error.value) return '连接失败'
  if (!health.value) return '检查中'
  return health.value.status === 'ok' ? '就绪' : '只读'
})

let timer: ReturnType<typeof setInterval> | undefined
let request: AbortController | undefined

async function refresh() {
  if (loading.value) return
  loading.value = true
  const current = new AbortController()
  request = current
  const timeout = setTimeout(() => current.abort(), 4000)
  try {
    const response = await fetch('/healthz', { signal: current.signal, cache: 'no-store' })
    if (!response.ok) throw new Error('health request failed')
    health.value = await response.json() as Health
    error.value = false
  } catch {
    health.value = undefined
    error.value = true
  } finally {
    clearTimeout(timeout)
    loading.value = false
    request = undefined
  }
}

onMounted(() => {
  void refresh()
  timer = setInterval(refresh, 10000)
})

onUnmounted(() => {
  clearInterval(timer)
  request?.abort()
})
</script>

<template>
  <section class="status-section" aria-labelledby="runtime-title">
    <div class="section-heading">
      <h2 id="runtime-title">运行状态</h2>
      <ElButton :loading="loading" @click="refresh">刷新</ElButton>
    </div>
    <div class="status-card" role="status" aria-live="polite">
      <div class="status-row">
        <h2>服务</h2>
        <ElTag :type="error ? 'danger' : health?.status === 'ok' ? 'success' : 'info'">
          {{ statusText }}
        </ElTag>
      </div>
      <dl v-if="health" class="detail-grid">
        <div><dt>MySQL</dt><dd>{{ health.db === 'up' ? '已连接' : '未连接' }}</dd></div>
        <div><dt>数据库结构</dt><dd>{{ health.schema === 'current' ? '当前版本' : '待处理' }}</dd></div>
      </dl>
      <p v-if="error" class="notice">无法获取本地服务的运行状态。</p>
      <p v-else-if="health?.reasons.length" class="notice">
        {{ health.reasons.map(reason => labels[reason] ?? '请检查本地服务配置。').join(' ') }}
      </p>
    </div>
  </section>
</template>
