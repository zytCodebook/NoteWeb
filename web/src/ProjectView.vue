<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, report, type Workspace } from './editorSession'
import ProjectPicker from './ProjectPicker.vue'
import SearchLauncher from './SearchLauncher.vue'
import { getProject, projectDocument, projectsPath, shortcutLabels, type Project, type RulePreview, type Rules } from './projects'

const route=useRoute(), router=useRouter()
const id=computed(()=>String(route.params.projectId ?? ''))
const view=computed(()=>route.name)
const project=ref<Project>(), workspaces=ref<Workspace[]>([])
const name=ref(''), description=ref(''), phase=ref('')
const bindingWorkspace=ref(''), bindingDirectory=ref('')
const shortcutKey=ref('tasks'), shortcutPath=ref('')
const inherited=ref(''), projectRules=ref(''), ruleRevision=ref<number>()
const selected=ref<string[]>([]), preview=ref<RulePreview>()
const error=ref(''), notice=ref(''), previewError=ref(''), loading=ref(true), saving=ref(false), makingPreview=ref(false)
let pending: AbortController | undefined
let previewRequest: AbortController | undefined

function apply(p: Project) {
  const old = project.value
  if (old?.binding?.workspaceId !== p.binding?.workspaceId || old?.binding?.directory !== p.binding?.directory) {
    selected.value=[]
    shortcutPath.value=''
  }
  project.value=p
  name.value=p.name;description.value=p.description;phase.value=p.phase
  bindingWorkspace.value=p.binding?.workspaceId ?? ''
  bindingDirectory.value=p.binding?.directory ?? ''
}

async function load() {
  pending?.abort();previewRequest?.abort()
  const request=new AbortController();pending=request
  const projectId=id.value
  loading.value=true;error.value='';notice.value='';selected.value=[];preview.value=undefined
  try {
    const [item, available, rules]=await Promise.all([
      getProject(projectId,request.signal),
      view.value==='project-settings' ? api<{workspaces:Workspace[]}>('/api/workspaces',{signal:request.signal}) : undefined,
      view.value==='project-rules' ? api<Rules>(projectsPath(projectId)+'/rules',{signal:request.signal}) : undefined,
    ])
    if(request.signal.aborted) return
    apply(item)
    if(available) workspaces.value=available.workspaces
    if(rules) {
      inherited.value=rules.globalRules.markdown;projectRules.value=rules.projectRules?.markdown ?? ''
      ruleRevision.value=rules.projectRules?.revision
      void refreshPreview()
    }
  } catch(cause){if(!request.signal.aborted) error.value=report(cause)}
  finally{if(!request.signal.aborted) loading.value=false}
}

watch([id,view],()=>void load(),{immediate:true})

async function saveProject(endpoint: string, method: string, payload: object, message: string) {
  if (!project.value || saving.value) return
  const projectId = id.value
  saving.value=true;error.value='';notice.value=''
  try {
    const value=await api<Project>(projectsPath(projectId)+endpoint,{method,body:JSON.stringify({...payload,expectedRevision:project.value.revision})})
    if(projectId!==id.value) return
    if(endpoint==='/binding') { selected.value=[]; shortcutPath.value='' }
    apply(value);notice.value=message
  } catch(cause){error.value=report(cause)} finally{saving.value=false}
}

async function saveRules() {
  if(ruleRevision.value===undefined || saving.value) return
  saving.value=true;error.value='';notice.value=''
  try {
    const rules=await api<Rules>(projectsPath(id.value)+'/rules',{method:'PUT',body:JSON.stringify({markdown:projectRules.value,expectedRevision:ruleRevision.value})})
    inherited.value=rules.globalRules.markdown;ruleRevision.value=rules.projectRules?.revision;notice.value='Project rules saved.'
    await refreshPreview()
  } catch(cause){error.value=report(cause)} finally{saving.value=false}
}

function addReference(path: string) {
  selected.value=selected.value.includes(path) ? selected.value.filter(value=>value!==path) : [...selected.value,path]
  void refreshPreview()
}

async function refreshPreview(checkSources = false) {
  if (!project.value || view.value!=='project-rules') return
  previewRequest?.abort()
  const request=new AbortController();previewRequest=request
  const projectId=id.value
  makingPreview.value=true;previewError.value='';preview.value=undefined
  try {
    if(checkSources) {
      const [item,rules]=await Promise.all([getProject(projectId,request.signal),api<Rules>(projectsPath(projectId)+'/rules',{signal:request.signal})])
      if(request.signal.aborted) return
      if (item.revision !== project.value?.revision) selected.value = []
      apply(item);inherited.value=rules.globalRules.markdown
    }
    const result=await api<RulePreview>(projectsPath(projectId)+'/rules/preview',{method:'POST',signal:request.signal,
      body:JSON.stringify({relativePaths:selected.value,expectedRevision:project.value.revision})})
    if(!request.signal.aborted) preview.value=result
  } catch(cause){if(!request.signal.aborted) previewError.value=report(cause)} finally{if(!request.signal.aborted) makingPreview.value=false}
}

async function copy() {
  const markdown=preview.value?.markdown
  if(markdown===undefined) return
  try {await navigator.clipboard.writeText(markdown);notice.value='Copied AGENTS.md.'}
  catch {previewError.value='Clipboard unavailable. Select the preview text to copy it.'}
}

function download() {
  const markdown=preview.value?.markdown
  if(markdown===undefined) return
  const url=URL.createObjectURL(new Blob([markdown],{type:'text/markdown;charset=utf-8'}))
  const anchor=document.createElement('a');anchor.href=url;anchor.download='AGENTS.md';anchor.click()
  setTimeout(()=>URL.revokeObjectURL(url),1000)
}

function openDocument(path: string) { if(project.value?.binding) void router.push(projectDocument(project.value,path)) }
function focus() { if (!saving.value && !loading.value) void refreshPreview(true) }
onMounted(()=>window.addEventListener('focus',focus))
onUnmounted(()=>{pending?.abort();previewRequest?.abort();window.removeEventListener('focus',focus)})
</script>

<template>
  <section class="workbench project-view">
    <div class="section-heading"><h1>{{ project?.name ?? 'Project' }}</h1>
      <div class="dialog-actions"><SearchLauncher :workspace-id="view==='project' ? project?.binding?.workspaceId : undefined"
        :project-id="view==='project' && project?.binding ? id : undefined" /><RouterLink to="/projects">All Projects</RouterLink></div>
    </div>
    <nav v-if="project" class="project-nav" aria-label="Project">
      <RouterLink :to="{name:'project',params:{projectId:id}}">Overview</RouterLink>
      <RouterLink :to="{name:'project-settings',params:{projectId:id}}">Project Settings</RouterLink>
      <RouterLink :to="{name:'project-rules',params:{projectId:id}}">Rules and Export</RouterLink>
    </nav>
    <p v-if="error" class="notice" role="alert">{{ error }} <button type="button" @click="load">Reload project</button></p>
    <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    <p v-if="loading" role="status">Loading project…</p>
    <template v-else-if="project && view==='project'">
      <div class="status-card"><p v-if="project.phase">{{ project.phase }}</p><p v-if="project.description" class="project-prose">{{ project.description }}</p>
        <RouterLink v-if="project.binding" :to="projectDocument(project)">Open Project Documents</RouterLink>
        <p v-else>Bind a workspace in Project Settings to open project documents.</p>
      </div>
      <section class="status-card"><h2>Document shortcuts</h2>
        <ul class="workspace-list"><li v-for="(label,key) in shortcutLabels" :key="key">
          <RouterLink v-if="project.binding && project.shortcuts[key]?.valid" :to="projectDocument(project,project.shortcuts[key]?.relativePath)">{{ label }}</RouterLink>
          <span v-else>{{ label }}</span>
          <small v-if="project.shortcuts[key] && !project.shortcuts[key]?.valid">Reselect required</small>
          <small v-else>{{ project.shortcuts[key]?.relativePath ?? 'Unselected' }}</small>
        </li></ul>
      </section>
      <section v-if="project.binding" class="status-card"><h2>Browse project documents</h2>
        <ProjectPicker :workspace-id="project.binding.workspaceId" :project-id="id" :base="project.binding.directory ?? ''" @choose="openDocument" />
      </section>
    </template>
    <template v-else-if="project && view==='project-settings'">
      <form class="status-card project-form" @submit.prevent="saveProject('', 'PATCH', {name,description,phase}, 'Project details saved.')">
        <h2>Project details</h2>
        <label for="project-name">Name</label><input id="project-name" v-model="name" required>
        <label for="project-description">Description</label><textarea id="project-description" v-model="description" />
        <label for="project-phase">Phase</label><input id="project-phase" v-model="phase">
        <button type="submit" :disabled="saving || !name.trim()">Save Project Details</button>
      </form>
      <form class="status-card project-form" @submit.prevent="saveProject('/binding','PUT',{workspaceId:bindingWorkspace,directory:bindingDirectory || null},'Workspace binding saved.')">
        <h2>Workspace binding</h2>
        <label for="binding-workspace">Workspace</label><select id="binding-workspace" v-model="bindingWorkspace" @change="bindingDirectory=''">
          <option value="">Unbound</option><option v-for="item in workspaces" :key="item.workspaceId" :value="item.workspaceId">{{ item.displayName }}{{ item.accessMode==='read_only' ? ' (read-only)' : '' }}</option>
        </select>
        <p v-if="bindingWorkspace">Selected folder: {{ bindingDirectory || 'Workspace root' }}</p>
        <ProjectPicker v-if="bindingWorkspace" :workspace-id="bindingWorkspace" folders @choose="bindingDirectory = $event" />
        <button type="submit" :disabled="saving">Save Binding</button>
      </form>
      <form v-if="project.binding" class="status-card project-form" @submit.prevent="saveProject('/shortcuts','PUT',{shortcuts:{[shortcutKey]:shortcutPath}},'Shortcut saved.')">
        <h2>Document shortcuts</h2>
        <label for="shortcut-key">Shortcut</label><select id="shortcut-key" v-model="shortcutKey" @change="shortcutPath=''">
          <option v-for="(label,key) in shortcutLabels" :key="key" :value="key">{{ label }}{{ project.shortcuts[key] && !project.shortcuts[key]?.valid ? ' (reselect)' : '' }}</option>
        </select>
        <p v-if="shortcutPath">Selected document: {{ shortcutPath }}</p>
        <ProjectPicker :workspace-id="project.binding.workspaceId" :project-id="id" :base="project.binding.directory ?? ''" @choose="shortcutPath=$event" />
        <div class="dialog-actions"><button type="submit" :disabled="saving || !shortcutPath">Save Shortcut</button>
          <button v-if="project.shortcuts[shortcutKey]" type="button" :disabled="saving" @click="saveProject('/shortcuts','PUT',{shortcuts:{[shortcutKey]:null}},'Shortcut cleared.')">Clear Shortcut</button></div>
      </form>
    </template>
    <template v-else-if="project && view==='project-rules'">
      <section class="status-card project-form"><h2>Inherited global rules</h2><pre id="inherited-rules">{{ inherited }}</pre><RouterLink to="/settings">Edit Global Rules</RouterLink></section>
      <form class="status-card project-form" @submit.prevent="saveRules"><h2>Project rules</h2>
        <label for="project-rules-source">Project rules Markdown</label><textarea id="project-rules-source" v-model="projectRules" rows="7" />
        <button type="submit" :disabled="saving || ruleRevision===undefined">Save Project Rules</button>
      </form>
      <section v-if="project.binding" class="status-card"><h2>Select references</h2>
        <ProjectPicker :workspace-id="project.binding.workspaceId" :project-id="id" :base="project.binding.directory ?? ''" :selected="selected" @choose="addReference" />
        <ul v-if="selected.length" class="workspace-list" aria-label="Selected references"><li v-for="path in selected" :key="path">{{ path }} <button type="button" :aria-label="'Remove '+path" @click="addReference(path)">Remove</button></li></ul>
      </section>
      <section class="status-card project-form"><h2>AGENTS.md preview</h2>
        <p v-if="previewError" role="alert" class="notice">{{ previewError }}</p><p v-if="makingPreview" role="status">Preparing preview…</p>
        <p v-if="preview?.suggestedPath">Suggested placement: <code>{{ preview.suggestedPath }}</code></p>
        <p v-else-if="preview">Export is available without a workspace binding.</p>
        <pre v-if="preview" id="rules-preview">{{ preview.markdown }}</pre>
        <div class="dialog-actions"><button type="button" :disabled="!preview" @click="copy">Copy</button><button type="button" :disabled="!preview" @click="download">Download AGENTS.md</button>
          <button type="button" :disabled="makingPreview" @click="refreshPreview(true)">Refresh Preview</button></div>
      </section>
    </template>
  </section>
</template>
