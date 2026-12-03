<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import WorkbenchDialog from './WorkbenchDialog.vue'
import { api, APIError, report, wsURL } from './editorSession'
import { unavailableGit, type GitView, type MutationResult, type TrashItem } from './workspaceActions'

const props = defineProps<{ kind: 'trash' | 'git'; workspaceId: string; canRestore: boolean; writeReason?: string }>()
const emit = defineEmits<{ cancel: []; restored: [result: MutationResult] }>()
const entries = ref<TrashItem[]>([])
const git = ref<GitView>()
const commits = ref<NonNullable<GitView['commits']>>([])
const nextOffset = ref<number>()
const history = ref(false)
const selected = ref<TrashItem>()
const error = ref('')
const notice = ref('')
const conflict = ref<{ current?: string; trash?: string }>()
const loading = ref(false)
const writing = ref(false)
const panelHeading = ref<HTMLElement>()
const cancelConfirmation = ref<HTMLButtonElement>()
const requests = new AbortController()
let trigger: HTMLElement | undefined
const base = wsURL(props.workspaceId)

async function loadTrash() {
  loading.value = true
  error.value = ''
  try { entries.value = (await api<{ entries: TrashItem[] }>(base + '/trash', { signal: requests.signal })).entries }
  catch (cause) { if (!requests.signal.aborted) error.value = report(cause) }
  finally { loading.value = false }
}

async function loadGit(offset?: number) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    const route = history.value ? '/git/log?' + new URLSearchParams({ offset: String(offset ?? 0), limit: '25' }) : '/git/status'
    git.value = await api<GitView>(base + route, { signal: requests.signal })
    commits.value = offset === undefined ? (git.value.commits ?? []) : [...commits.value, ...(git.value.commits ?? [])]
    nextOffset.value = git.value.nextOffset
  } catch (cause) { if (!requests.signal.aborted) error.value = report(cause) }
  finally { loading.value = false }
}

function switchGit(showHistory: boolean) {
  history.value = showHistory
  git.value = undefined
  commits.value = []
  nextOffset.value = undefined
  void loadGit()
}

async function confirm(item: TrashItem, event: MouseEvent) {
  trigger = event.currentTarget as HTMLElement
  selected.value = item
  conflict.value = undefined
  error.value = ''
  await nextTick()
  cancelConfirmation.value?.focus()
}

async function closeConfirmation() {
  selected.value = undefined
  conflict.value = undefined
  error.value = ''
  await nextTick()
  if (trigger?.isConnected) trigger.focus()
  else panelHeading.value?.focus()
  trigger = undefined
}

function cancel() {
  if (writing.value) return
  if (selected.value) void closeConfirmation()
  else emit('cancel')
}

async function restore() {
  const item = selected.value
  if (!item || !props.canRestore || writing.value || loading.value) return
  writing.value = true
  error.value = ''
  conflict.value = undefined
  try {
    const result = await api<MutationResult>(base + '/trash/' + encodeURIComponent(item.entryId) + '/restore', { method: 'POST' })
    if (requests.signal.aborted) return
    writing.value = false
    await closeConfirmation()
    notice.value = result.indexState === 'pending_reindex' ? 'Note restored. Index update is pending.' : 'Note restored.'
    emit('restored', result)
    await loadTrash()
    await nextTick()
    if (!requests.signal.aborted && document.activeElement === document.body) panelHeading.value?.focus()
  } catch (cause) {
    if (cause instanceof APIError && cause.code === 'E_RESTORE_CONFLICT') {
      error.value = 'The original path is occupied. The note in Trash is still available.'
      conflict.value = { current: cause.currentHash, trash: cause.trashHash }
    } else error.value = report(cause)
  } finally { writing.value = false }
}

onMounted(() => props.kind === 'trash' ? void loadTrash() : void loadGit())
onUnmounted(() => requests.abort())
</script>

<template>
  <WorkbenchDialog :title="selected ? 'Restore note?' : kind === 'trash' ? 'Workspace Trash' : 'Workspace Git'" @cancel="cancel">
    <div class="workspace-panel">
      <p v-if="kind === 'trash' && !canRestore" class="notice">{{ writeReason || 'Restore is unavailable in this workspace.' }}</p>
      <p v-if="error" class="notice" role="alert">{{ error }}</p>
      <template v-if="selected">
        <p>Restore <strong>{{ selected.relativePath }}</strong> to its original location?</p>
        <dl v-if="conflict" class="workspace-hashes">
          <dt>Current file SHA-256</dt><dd><code>{{ conflict.current || 'Unavailable for this entry' }}</code></dd>
          <dt>Trash payload SHA-256</dt><dd><code>{{ conflict.trash || selected.revision }}</code></dd>
        </dl>
        <div class="dialog-actions">
          <button type="button" :disabled="!canRestore || writing || loading" @click="restore">Confirm Restore</button>
          <button ref="cancelConfirmation" type="button" :disabled="writing" @click="closeConfirmation">Cancel</button>
        </div>
      </template>
      <section v-if="kind === 'trash'" v-show="!selected">
        <p v-if="notice" role="status">{{ notice }}</p>
        <button ref="panelHeading" type="button" :disabled="loading" @click="loadTrash">Refresh Trash</button>
        <p v-if="loading" role="status">Loading Trash…</p>
        <p v-else-if="!entries.length && !error">Trash is empty.</p>
        <ul v-else class="workspace-list trash-list">
          <li v-for="item in entries" :key="item.entryId">
            <div><strong>{{ item.relativePath }}</strong><small>{{ new Date(item.deletedAt).toLocaleString() }}</small></div>
            <span v-if="item.restorePending">Restored · Index pending</span>
            <button v-else type="button" :aria-label="'Restore ' + item.relativePath" :disabled="!canRestore || writing || loading" @click="confirm(item, $event)">Restore</button>
          </li>
        </ul>
      </section>
      <template v-else>
        <div class="dialog-actions">
          <button type="button" :aria-pressed="!history" :disabled="loading" @click="switchGit(false)">Status</button>
          <button type="button" :aria-pressed="history" :disabled="loading" @click="switchGit(true)">History</button>
        </div>
        <p v-if="loading && !git" role="status">Reading Git…</p>
        <p v-if="git && !git.available" class="notice git-unavailable" role="status">{{ unavailableGit[git.reason ?? ''] || 'Git is unavailable for this workspace.' }}</p>
        <template v-if="git?.available">
          <p class="git-branch"><strong>{{ git.branch }}</strong><span v-if="git.unborn"> · No commits yet</span></p>
          <template v-if="!history">
            <p v-if="!git.entries?.length">The worktree is clean.</p>
            <ul v-else class="workspace-list git-paths">
              <li v-for="item in git.entries" :key="item.relativePath">
                <code>{{ item.status }}</code><span v-if="item.originalRelativePath">{{ item.originalRelativePath }} → </span><span>{{ item.relativePath }}</span>
              </li>
            </ul>
          </template>
          <template v-else>
            <p v-if="!commits.length">There are no commits to show.</p>
            <ul v-else class="workspace-list git-commits">
              <li v-for="commit in commits" :key="commit.id">
                <strong>{{ commit.subject }}</strong>
                <small><code :title="commit.id">{{ commit.id.slice(0, 12) }}</code> · {{ commit.author }} · {{ new Date(commit.timestamp).toLocaleString() }}</small>
              </li>
            </ul>
            <button v-if="nextOffset !== undefined" type="button" :disabled="loading" @click="loadGit(nextOffset)">Load More History</button>
          </template>
        </template>
      </template>
    </div>
  </WorkbenchDialog>
</template>
