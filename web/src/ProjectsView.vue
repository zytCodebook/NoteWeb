<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SearchLauncher from './SearchLauncher.vue'
import { api, report } from './editorSession'
import type { Project } from './projects'

const route=useRoute()
const router=useRouter()
const list=ref<Project[]>([])
const creating=ref(route.query.new === '1')
const name=ref(''), description=ref(''), phase=ref('')
const error=ref(''), saving=ref(false)
onMounted(async()=>{try {list.value=(await api<{projects:Project[]}>('/api/projects')).projects} catch (cause){error.value=report(cause)}})
async function create() {
  if (saving.value) return
  saving.value=true;error.value=''
  try {
    const project=await api<Project>('/api/projects',{method:'POST',body:JSON.stringify({name:name.value,description:description.value,phase:phase.value})})
    await router.push({name:'project',params:{projectId:project.projectId}})
  } catch(cause) {error.value=report(cause)} finally {saving.value=false}
}
</script>

<template>
  <section class="workbench project-view">
    <div class="section-heading"><h1>Projects</h1><div class="dialog-actions"><SearchLauncher /><button type="button" @click="creating = true">New Project</button></div></div>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>
    <form v-if="creating" class="status-card project-form" @submit.prevent="create">
      <h2>New Project</h2>
      <label for="new-project-name">Name</label><input id="new-project-name" v-model="name" required>
      <label for="new-project-description">Description</label><textarea id="new-project-description" v-model="description" />
      <label for="new-project-phase">Phase</label><input id="new-project-phase" v-model="phase">
      <div class="dialog-actions"><button type="submit" :disabled="saving || !name.trim()">Create Project</button><button type="button" @click="creating=false">Cancel</button></div>
    </form>
    <ul class="workspace-list"><li v-for="project in list" :key="project.projectId">
      <RouterLink :to="{name:'project',params:{projectId:project.projectId}}">{{ project.name }}</RouterLink><span>{{ project.phase }}</span>
    </li></ul>
  </section>
</template>
