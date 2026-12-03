<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { theme } from './appearance'
import SearchLauncher from './SearchLauncher.vue'
import { api, report } from './editorSession'
import type { Rules } from './projects'

const value=ref(''), revision=ref<number>(), error=ref(''), saved=ref(false), pending=ref(false)
async function load() {
  pending.value=true; error.value=''
  try {const rules=await api<Rules>('/api/rules/global');value.value=rules.globalRules.markdown;revision.value=rules.globalRules.revision}
  catch(cause){error.value=report(cause)} finally{pending.value=false}
}
async function save() {
  if (revision.value===undefined || pending.value) return
  pending.value=true;error.value='';saved.value=false
  try {
    const rules=await api<Rules>('/api/rules/global',{method:'PUT',body:JSON.stringify({markdown:value.value,expectedRevision:revision.value})})
    revision.value=rules.globalRules.revision;saved.value=true
  } catch(cause){error.value=report(cause)} finally{pending.value=false}
}
onMounted(load)
</script>

<template>
  <section class="workbench project-view">
    <div class="section-heading"><h1>Settings</h1><SearchLauncher /></div>
    <div class="status-card project-form"><label for="settings-appearance">Appearance</label><select id="settings-appearance" v-model="theme"><option value="light">Light</option><option value="dark">Dark</option><option value="system">System</option></select></div>
    <form class="status-card project-form" @submit.prevent="save">
      <h2>Global rules</h2>
      <label for="global-rules">Global rules Markdown</label><textarea id="global-rules" v-model="value" rows="9" @input="saved=false" />
      <p v-if="error" class="notice" role="alert">{{ error }}</p><p v-if="saved" role="status">Global rules saved.</p>
      <div class="dialog-actions"><button type="submit" :disabled="pending || revision===undefined">Save Global Rules</button><button type="button" :disabled="pending" @click="load">Reload</button></div>
    </form>
  </section>
</template>
