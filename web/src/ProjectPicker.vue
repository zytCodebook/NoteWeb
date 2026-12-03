<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { api, report, wsURL } from './editorSession'
import type { TreeEntry } from './WorkspaceTree.vue'

const props = defineProps<{ workspaceId: string; projectId?: string; base?: string; folders?: boolean; selected?: string[] }>()
const emit = defineEmits<{ choose: [relativePath: string] }>()
const current = ref('')
const entries = ref<TreeEntry[]>([])
const error = ref('')
const loading = ref(false)
let request: AbortController | undefined

async function go(path: string) {
  request?.abort()
  const pending = new AbortController()
  request = pending
  current.value = path
  entries.value = []
  error.value = ''
  if (!props.workspaceId) return
  loading.value = true
  try {
    const params = new URLSearchParams()
    if (path) params.set('directory', path)
    if (props.projectId) params.set('projectId', props.projectId)
    const result = await api<{ entries: TreeEntry[] }>(wsURL(props.workspaceId) + '/tree?' + params, { signal: pending.signal })
    if (!pending.signal.aborted) entries.value = result.entries
  } catch (cause) { if (!pending.signal.aborted) error.value = report(cause) }
  finally { if (!pending.signal.aborted) loading.value = false }
}

watch(() => [props.workspaceId, props.projectId, props.base], () => void go(props.base ?? ''), { immediate: true })
onBeforeUnmount(() => request?.abort())
</script>

<template>
  <div class="project-picker" v-if="workspaceId">
    <div class="section-heading"><strong>{{ current || 'Workspace root' }}</strong>
      <button v-if="current !== (base ?? '')" type="button" @click="go(current.split('/').slice(0, -1).join('/'))">Parent folder</button>
      <button v-if="folders" type="button" :disabled="loading || !!error" @click="emit('choose', current)">Use this folder</button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p><p v-else-if="loading" role="status">Loading folder…</p>
    <ul v-else>
      <li v-for="entry in entries.filter(item => !folders || item.kind === 'directory')" :key="entry.relativePath">
        <button v-if="entry.kind === 'directory' || !selected" type="button" @click="entry.kind === 'directory' ? go(entry.relativePath) : emit('choose', entry.relativePath)">{{ entry.name }}</button>
        <label v-else><input type="checkbox" :checked="selected.includes(entry.relativePath)" @change="emit('choose', entry.relativePath)"> {{ entry.name }}</label>
      </li>
    </ul>
  </div>
</template>
