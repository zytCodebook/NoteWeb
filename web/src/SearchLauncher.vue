<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, APIError, report, type Workspace } from './editorSession'
import WorkbenchDialog from './WorkbenchDialog.vue'

interface Freshness { workspaceId: string; state: string; reason?: string }
interface Hit {
  workspaceId: string
  workspaceName: string
  relativePath: string
  pathKey: string
  title: string
  matchedField?: string
  projectId?: string
  snippet: { text: string; match: boolean }[]
}
interface SearchResult { hits: Hit[]; freshness: Freshness[]; nextCursor?: string }
interface TagsResult { tags: string[]; freshness: Freshness[] }

const props = defineProps<{ workspaceId?: string; projectId?: string;workspaces?: Workspace[] }>()
const route = useRoute()
const router = useRouter()
const trigger = ref<HTMLButtonElement>()
const visible = ref(false)
const scope = ref<'all' | 'workspace'>('all')
const keyword = ref('')
const selected = ref<string[]>([])
const availableTags = ref<string[]>([])
const loadedWorkspaces = ref<Workspace[]>([])
const results = ref<Hit[]>([])
const nextCursor = ref<string>()
const status = ref<Freshness[]>([])
const tagStatus = ref<Freshness[]>([])
const hasResult = ref(false)
const searching = ref(false)
const loadingTags = ref(false)
const searchError = ref('')
const tagsError = ref('')
const nameLookup = computed(() => new Map((props.workspaces ?? loadedWorkspaces.value).map(w => [w.workspaceId, w.displayName])))
const problems = computed(() => (hasResult.value ? status.value : tagStatus.value).filter(item => item.state !== 'current'))
const eligible = computed(() => !!keyword.value.trim() || selected.value.length > 0)
const scopes = computed(() => scope.value === 'workspace' && props.workspaceId
  ? { scope: 'workspace', workspaceId: props.workspaceId } : { scope: 'all' })
const freshnessMessages: Record<string, string> = {
  workspace_unavailable: 'Workspace folder is unavailable. Its results are excluded.',
  path_key_fold_unconfirmed: 'Volume rules are unconfirmed. Its results are excluded.',
  path_key_profile_mismatch: 'The index needs a rebuild. Its results are excluded.',
  path_key_index_unavailable: 'The search index is unavailable for this workspace.',
  reconciliation_pending: 'External changes are still being checked.',
  db_unavailable: 'MySQL is unavailable. Search is paused.',
  schema_unapplied: 'Apply the database migrations to enable search.',
  schema_behind: 'Database migrations are pending. Search is paused.',
  schema_dirty: 'Database migration needs repair. Search is paused.',
  schema_ahead: 'The database schema requires a compatible app version.',
  schema_unavailable: 'The database migration status could not be verified.',
}

let opener: HTMLElement | undefined
let tagsRequest: AbortController | undefined
let searchRequest: AbortController | undefined
let listRequest: AbortController | undefined
let debounce: ReturnType<typeof setTimeout> | undefined
let navigation = 0

function params() {
  const query = new URLSearchParams({ scope: scopes.value.scope })
  if (scopes.value.workspaceId) query.set('workspaceId', scopes.value.workspaceId)
  if (scopes.value.scope==='workspace' && props.projectId) query.set('projectId',props.projectId)
  return query
}

function cancelSearch() {
  clearTimeout(debounce)
  searchRequest?.abort()
  searchRequest = undefined
  searching.value = false
}

function resetSearch() {
  cancelSearch()
  results.value = []
  status.value = []
  hasResult.value = false
  nextCursor.value = undefined
  searchError.value = ''
}

async function loadTags() {
  tagsRequest?.abort()
  const request = new AbortController()
  tagsRequest = request
  loadingTags.value = true
  tagsError.value = ''
  try {
    const reply = await api<TagsResult>('/api/tags?' + params(), { signal: request.signal })
    if (tagsRequest !== request || request.signal.aborted) return
    availableTags.value = Array.from(new Set([...reply.tags, ...selected.value])).sort()
    tagStatus.value = reply.freshness
  } catch (error) { if (!request.signal.aborted) tagsError.value = report(error) }
  finally { if (tagsRequest === request) loadingTags.value = false }
}

async function search(cursor?: string) {
  if (!visible.value || !eligible.value) return
  cancelSearch()
  const request = new AbortController()
  searchRequest = request
  const query = params()
  if (keyword.value.trim()) query.set('q', keyword.value.trim())
  for (const tag of selected.value) query.append('tag', tag)
  if (cursor) query.set('cursor', cursor)
  searching.value = true
  searchError.value = ''
  try {
    const reply = await api<SearchResult>('/api/search?' + query, { signal: request.signal })
    if (searchRequest !== request || request.signal.aborted) return
    const next = cursor ? [...results.value, ...reply.hits] : reply.hits
    results.value = Array.from(new Map(next.map(hit => [hit.workspaceId + '/' + hit.pathKey, hit])).values())
    nextCursor.value = reply.nextCursor
    status.value = reply.freshness
    hasResult.value = true
  } catch (error) {
    if (request.signal.aborted) return
    if (cursor && error instanceof APIError && error.code === 'E_SEARCH_INVALID') {
      resetSearch()
      void search()
    } else searchError.value = report(error)
  } finally { if (searchRequest === request) searching.value = false }
}

function scheduleSearch() {
  resetSearch()
  if (visible.value && eligible.value) debounce = setTimeout(() => void search(), 220)
}

watch([keyword, selected], scheduleSearch, { flush: 'sync' })
watch(scope, () => {
  selected.value = []
  availableTags.value = []
  tagStatus.value = []
  scheduleSearch()
  if (visible.value) void loadTags()
}, { flush: 'sync' })

function launch(event?: Event) {
  if (visible.value || document.querySelector('dialog[open]')) return
  const focused = event?.currentTarget ?? document.activeElement
  opener = focused instanceof HTMLElement && focused !== document.body ? focused : trigger.value
  keyword.value = ''
  selected.value = []
  scope.value = props.workspaceId ? 'workspace' : 'all'
  visible.value = true
  void loadTags()
  if (!props.workspaces) {
    listRequest = new AbortController()
    const request = listRequest
    void api<{ workspaces: Workspace[] }>('/api/workspaces', { signal: request.signal }).then(reply => {
      if (!request.signal.aborted) loadedWorkspaces.value = reply.workspaces
    }).catch(() => {})
  }
}

async function close(restore = true) {
  visible.value = false
  resetSearch()
  tagsRequest?.abort()
  listRequest?.abort()
  const target = opener
  opener = undefined
  await nextTick()
  if (restore && target?.isConnected) target.focus({ preventScroll: true })
}

function selectTag(tag: string, checked: boolean) {
  selected.value = checked ? [...selected.value, tag] : selected.value.filter(item => item !== tag)
}

async function openHit(hit: Hit) {
  await close(false)
  // The workspace route activates the root and then loads the selected tab.
  await router.push({ name: 'knowledge', params: { workspaceId: hit.workspaceId },
    query: { note: hit.relativePath, projectId:hit.projectId,searchOpen: `${Date.now()}-${++navigation}` } })
}

function keys(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k' && !document.querySelector('dialog[open]')) {
    event.preventDefault()
    launch()
  }
}

watch(() => route.fullPath, () => { if (visible.value) void close(false) }, { flush: 'sync' })
onMounted(() => window.addEventListener('keydown', keys))
onUnmounted(() => { window.removeEventListener('keydown', keys); void close(false) })
</script>

<template>
  <button ref="trigger" type="button" aria-haspopup="dialog" @click="launch">Find Note <kbd>Ctrl+K</kbd></button>
  <WorkbenchDialog v-if="visible" title="Search notes" @cancel="close()">
    <form class="search-form" @submit.prevent="search()">
      <div><label for="find-note">Keyword</label><input id="find-note" v-model="keyword" type="search" autofocus autocomplete="off"></div>
      <div v-if="workspaceId"><label for="search-scope">Scope</label><select id="search-scope" v-model="scope"><option value="workspace">{{ projectId ? 'This project' : 'This workspace' }}</option><option value="all">All workspaces</option></select></div>
      <button type="submit" :disabled="!eligible || searching">Search</button>
    </form>
    <fieldset class="search-tags">
      <legend>Filter by tags</legend>
      <p v-if="loadingTags" role="status">Loading tags…</p>
      <p v-else-if="tagsError" role="alert">{{ tagsError }}</p>
      <p v-else-if="!availableTags.length">No available tags in this scope.</p>
      <div v-else class="search-tag-grid">
        <label v-for="tag in availableTags" :key="tag"><input type="checkbox" :checked="selected.includes(tag)" :disabled="selected.length >= 16 && !selected.includes(tag)" @change="selectTag(tag, ($event.target as HTMLInputElement).checked)"> {{ tag }}</label>
      </div>
    </fieldset>
    <div v-if="problems.length" class="notice search-freshness" aria-live="polite">
      <ul><li v-for="item in problems" :key="item.workspaceId"><strong>{{ nameLookup.get(item.workspaceId) ?? 'Workspace' }}</strong> · Pending. {{ freshnessMessages[item.reason ?? ''] ?? 'Index freshness is pending.' }}</li></ul>
      <button type="button" @click="loadTags(); search()">Refresh status</button>
    </div>
    <p v-if="searching" role="status">Searching…</p>
    <p v-if="searchError" role="alert">{{ searchError }}</p>
    <p v-if="hasResult && !results.length && !searching" role="status">No matching notes.</p>
    <ol v-if="results.length" class="search-results" aria-label="Search results">
      <li v-for="hit in results" :key="hit.workspaceId + '/' + hit.pathKey">
        <button type="button" class="search-hit" @click="openHit(hit)">
          <strong>{{ hit.title }}</strong><small>{{ hit.workspaceName }} / {{ hit.relativePath }}</small>
          <span v-if="hit.snippet.length" class="search-snippet"><template v-for="(part, index) in hit.snippet" :key="index"><mark v-if="part.match">{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></span>
        </button>
      </li>
    </ol>
    <button v-if="nextCursor" type="button" :disabled="searching" @click="search(nextCursor)">Load more</button>
  </WorkbenchDialog>
</template>
