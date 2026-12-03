<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import HealthView from './HealthView.vue'
import { getRecents, resumeRoute, type RecentDocument } from './readingState'
import { api, type Workspace } from './editorSession'
import WorkbenchDialog from './WorkbenchDialog.vue'
import SearchLauncher from './SearchLauncher.vue'

const lastOpened = ref<RecentDocument | null>(null)
const recents = ref<RecentDocument[]>([])
const loading = ref(true)
const unavailable = ref(false)
const showNew = ref(false)
const newButton = ref<HTMLButtonElement>()
const workspaces = ref<Workspace[]>([])
const writable = computed(() => workspaces.value.filter(workspace => workspace.state === 'active' && workspace.capabilities.includes('create')))
const active = computed(() => workspaces.value.filter(workspace => workspace.state === 'active'))
const loadingChoices = ref(false)
const choiceError = ref(false)

async function chooseWorkspace() {
  showNew.value = true
  loadingChoices.value = true
  choiceError.value = false
  try { workspaces.value = (await api<{ workspaces: Workspace[] }>('/api/workspaces')).workspaces }
  catch { choiceError.value = true }
  finally { loadingChoices.value = false }
}

async function closeNew() {
  showNew.value = false
  await nextTick()
  newButton.value?.focus()
}

onMounted(async () => {
  try {
    const result = await api<Awaited<ReturnType<typeof getRecents>>>('/api/recents')
    lastOpened.value = result.lastOpened
    recents.value = result.recents
  } catch {
    unavailable.value = true
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <section class="workbench">
    <div class="section-heading">
      <h1>工作台</h1>
      <div class="dialog-actions"><SearchLauncher /><button ref="newButton" type="button" @click="chooseWorkspace">New Note</button><RouterLink to="/projects?new=1">New Project</RouterLink><RouterLink to="/knowledge">管理工作区</RouterLink></div>
    </div>
    <section class="status-card" aria-labelledby="recent-title">
      <div class="section-heading">
        <h2 id="recent-title">最近阅读</h2>
        <RouterLink v-if="lastOpened?.available" :to="resumeRoute(lastOpened)">继续上次阅读</RouterLink>
      </div>
      <p v-if="unavailable" role="alert">无法读取最近阅读记录。</p>
      <ul v-else-if="recents.length" class="workspace-list">
        <li v-for="item in recents" :key="item.workspaceId + '/' + item.relativePath">
          <RouterLink v-if="item.available" :to="resumeRoute(item)">{{ item.relativePath }}</RouterLink>
          <span v-else>{{ item.relativePath }}（文档不可用）</span>
          <RouterLink v-if="item.projectId" :to="{name:'project',params:{projectId:item.projectId}}">{{ item.projectName }}</RouterLink>
          <RouterLink v-else :to="{ name: 'knowledge', params: { workspaceId: item.workspaceId } }">{{ item.workspaceName || '工作区' }}</RouterLink>
        </li>
      </ul>
      <p v-else-if="!loading">还没有阅读记录。</p>
    </section>
    <HealthView />
    <WorkbenchDialog v-if="showNew" title="New Note" @cancel="closeNew">
      <p v-if="loadingChoices" role="status">Loading workspaces…</p>
      <p v-else-if="choiceError" role="alert">Could not load workspaces.</p>
      <template v-else>
        <p v-if="!writable.length">Open a workspace to check its access mode, or register a folder with write access.</p>
        <ul class="workspace-list">
          <li v-for="item in writable.length ? writable : active" :key="item.workspaceId"><RouterLink :to="{ name: 'knowledge', params: { workspaceId: item.workspaceId }, query: { new: '1' } }">{{ item.displayName }}</RouterLink></li>
        </ul>
      </template>
      <RouterLink :to="{ name: 'knowledge', query: { new: '1' } }">Register Workspace</RouterLink>
    </WorkbenchDialog>
  </section>
</template>
