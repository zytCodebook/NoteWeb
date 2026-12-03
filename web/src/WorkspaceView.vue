<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import WorkspaceTree, { type TreeEntry } from './WorkspaceTree.vue'
import { decorateReader } from './readerContent'
import { useReaderOutline } from './readerOutline'
import { getRecents, type ReadingPosition } from './readingState'
import EditorPane from './EditorPane.vue'
import WorkbenchDialog from './WorkbenchDialog.vue'
import WorkspacePanel from './WorkspacePanel.vue'
import type { MutationResult } from './workspaceActions'
import SearchLauncher from './SearchLauncher.vue'
import { getProject, type Project } from './projects'
import { api, APIError, discardTab, fetchDocument, findTab, lastPath, loadTab, localSession, refreshSearchTab, removeTab, report, restoreDraft,
  rekeyTab, saveCopy, saveTab, scheduleDraft, tabs, updateSource, wsURL, type DocumentData, type EditorTab, type Layout, type Workspace } from './editorSession'

const messages: Record<string, string> = {
  E_DB_UNAVAILABLE: 'MySQL 暂不可用。仍可阅读，编辑缓冲会保留，保存和草稿写入已暂停。',
  E_SCHEMA_PENDING: '数据库结构待处理。仍可阅读，编辑缓冲会保留，保存和草稿写入已暂停。',
  E_WORKSPACE_OVERLAP: '该文件夹与已有工作区重叠。',
  E_WORKSPACE_UNAVAILABLE: '工作区目录已移动、替换或无法访问。',
  E_WORKSPACE_UNKNOWN: '工作区不存在。',
  E_PATH_INVALID: '文件夹或文档路径无效。',
  E_PATH_OUTSIDE_ROOT: '无法访问工作区边界之外或受限制的路径。',
  E_PATH_REPARSE: '该路径是工作区内的重解析条目，请从目录树打开实际文件。',
  E_PATH_CHANGED: '路径刚刚发生变化，请刷新目录树。',
  E_NOT_FOUND: '找不到该 Markdown 文档。请检查文件名及大小写。',
  E_OS_ACCESS_DENIED: '当前账户没有访问权限。',
  E_DOCUMENT_UNSUPPORTED: '文档须为 UTF-8 编码且不超过 2 MiB。',
  E_PROJECT_SCOPE: 'This path is outside the project binding.',
  E_PROJECT_UNKNOWN: 'Project not found.',
  E_CATALOG_UNAVAILABLE: '无法读取当前版本的工作区目录记录。',
}

const route = useRoute()
const router = useRouter()
const workspaces = ref<Workspace[]>([])
const children = ref<Record<string, TreeEntry[]>>({})
const expanded = ref(new Set<string>())
const noteHTML = ref<string>()
const article = ref<HTMLElement>()
const rootPath = ref('')
const registrationMode = ref<'read_only' | 'read_write'>('read_only')
const error = ref('')
const linkError = ref('')
const ready = ref(false)
const loadingNote = ref(false)
const registering = ref(false)
const readOnlyReason = ref<string>()
const workspaceId = computed(() => String(route.params.workspaceId ?? ''))
const note = computed(() => typeof route.query.note === 'string' ? route.query.note : '')
const active = computed(() => workspaces.value.find(item => item.workspaceId === workspaceId.value))
const projectId = computed(() => typeof route.query.projectId === 'string' ? route.query.projectId : undefined)
const project = ref<Project>()
const authorizedTab = ref<EditorTab>()
const tab = computed(() => {
  const item = findTab(workspaceId.value, note.value)
  return !projectId.value || (item === authorizedTab.value && item?.projectId === projectId.value) ? item : undefined
})
const projectQuery = (): Record<string, string> => projectId.value ? { projectId: projectId.value } : {}
const workspaceTabs = computed(() => tabs.filter(item => {
  if (item.id !== workspaceId.value) return false
  if (!projectId.value) return true
  const binding = project.value?.binding
  return binding?.workspaceId === item.id && (!binding.directory || item.path.startsWith(binding.directory + '/'))
}))
const editor = ref<InstanceType<typeof EditorPane>>()
const main = ref<HTMLElement>()
const mainWidth = ref(0)
const uploadInput = ref<HTMLInputElement>()
const { headings, currentHeading, setArticle, scrollTo, position, refresh: refreshOutline } = useReaderOutline()
const width = ref(window.innerWidth)
const treePreference = ref(true)
const outlinePreference = ref(true)
const temporaryTree = ref(false)
const temporaryOutline = ref(false)
const previewOpen = computed(() => tab.value?.editing && tab.value.layout !== 'source')
const effectiveLayout = computed<Layout>(() => {
  const selected = tab.value?.layout ?? 'source'
  return (selected === 'right' || selected === 'split') && mainWidth.value < 880 ? 'full' : selected
})
const showTree = computed(() => width.value >= 960 ? treePreference.value : temporaryTree.value)
const showOutline = computed(() => !previewOpen.value && headings.value.length > 0 &&
  (width.value >= 1200 ? outlinePreference.value : temporaryOutline.value))
const canEdit = computed(() => (!projectId.value || project.value?.binding?.workspaceId === workspaceId.value) && !readOnlyReason.value && active.value?.state === 'active' && active.value.accessMode === 'read_write')
const canCreate = computed(() => canEdit.value && active.value?.capabilities.includes('create'))
const canSave = computed(() => canEdit.value && active.value?.capabilities.includes('save'))

type FileAction = 'rename' | 'delete'
type Overlay = 'new' | 'copy' | 'close' | 'discard' | 'compare' | FileAction | 'resolve-mutation'
const overlay = ref<Overlay>()
const overlayTab = ref<EditorTab>()
const dialogError = ref('')
const busy = ref(false)
const destination = ref('')
const destinationInput = ref<HTMLInputElement>()
const fileAction = ref<FileAction>('rename')
const panel = ref<'git' | 'trash'>()
const mutationNotice = ref('')
let panelOpener: HTMLElement | undefined
const comparedSource = ref('')
const comparedDisk = ref<string>()
const dialogTitle = computed(() => ({ new: 'New Note', copy: 'Save as Copy', close: 'Close document', discard: 'Discard changes?',
  compare: 'Compare with disk', rename: 'Rename note', delete: 'Move note to Trash?',
  'resolve-mutation': 'Resolve edits first' })[overlay.value ?? 'new'])
const canMutate = (action: FileAction | 'restore') => canEdit.value && !!active.value?.capabilities.includes(action)
const mutationReady = (item?: EditorTab) => !!item?.document && !item.saving && !item.uploading
let opener: HTMLElement | undefined
let resizeObserver: ResizeObserver | undefined

let csrf = ''
let timer: ReturnType<typeof setInterval> | undefined
let viewRequest: AbortController | undefined
let noteRequest: AbortController | undefined
let preparedNote: DocumentData | undefined
let reading: { workspaceId: string; relativePath: string; projectId?: string; saved: string } | undefined
let visibleDocument: EditorTab | undefined
let positionTimer: ReturnType<typeof setTimeout> | undefined
let positionQueue = Promise.resolve()
let mounted = true

async function writeReading(endpoint: string, method: string, body: object) {
  const response = await fetch('/api/recents/' + endpoint, {
    method, keepalive: true,
    headers: { 'Content-Type': 'application/json', 'X-DevKnowledge-CSRF': csrf },
    body: JSON.stringify(body),
  })
  if (!response.ok) throw new Error('Cannot update local reading state')
}

function savePosition() {
  clearTimeout(positionTimer)
  const entry = reading
  if (!entry || readOnlyReason.value || !article.value || findTab(entry.workspaceId, entry.relativePath)?.editing) return
  refreshOutline()
  const anchor = position()
  if (new TextEncoder().encode(anchor.headingId).length > 1024) anchor.headingId = ''
  const next = JSON.stringify(anchor)
  if (entry.saved === next) return
  entry.saved = next
  positionQueue = positionQueue.then(() => writeReading('position', 'PUT', {
    workspaceId: entry.workspaceId, relativePath: entry.relativePath, projectId: entry.projectId, position: anchor,
  })).catch(() => {
    if (entry.saved === next) entry.saved = ''
  })
}

function schedulePosition() {
  if (!reading) return
  clearTimeout(positionTimer)
  positionTimer = setTimeout(savePosition, 300)
}

function restorePosition(anchor: ReadingPosition) {
  if (!anchor.headingId || !scrollTo(anchor.headingId, anchor.headingOffset)) {
    window.scrollTo({ top: anchor.scrollOffset })
  }
}

function onResize() {
  const next = window.innerWidth
  if ((next < 960) !== (width.value < 960)) temporaryTree.value = false
  if ((next < 1200) !== (width.value < 1200)) temporaryOutline.value = false
  width.value = next
}

function toggleTree() { if (width.value >= 960) treePreference.value = !treePreference.value; else temporaryTree.value = !temporaryTree.value }
function toggleOutline() { if (width.value >= 1200) outlinePreference.value = !outlinePreference.value; else temporaryOutline.value = !temporaryOutline.value }

function explain(cause: unknown) {
  return cause instanceof Error && messages[cause.message] || '无法完成操作，请刷新后重试。'
}

async function refreshHealth() {
  try {
    const health = await api<{ status: string; db: string }>('/healthz')
    readOnlyReason.value = health.status === 'ok' ? undefined
      : messages[health.db === 'down' ? 'E_DB_UNAVAILABLE' : 'E_SCHEMA_PENDING']
  } catch {
    readOnlyReason.value = '无法确认服务状态。'
  }
}

async function refreshWorkspaces() {
  const result = await api<{ workspaces: Workspace[] }>('/api/workspaces')
  workspaces.value = result.workspaces
}

onMounted(async () => {
  window.addEventListener('resize', onResize)
  window.addEventListener('scroll', schedulePosition, { passive: true })
  window.addEventListener('pagehide', savePosition)
  window.addEventListener('keydown', shortcuts)
  window.addEventListener('beforeunload', protectNavigation)
  resizeObserver = new ResizeObserver(entries => { mainWidth.value = entries[0]?.contentRect.width ?? 0 })
  if (main.value) resizeObserver.observe(main.value)
  try {
    csrf = await localSession()
    await Promise.all([refreshWorkspaces(), refreshHealth()])
    if (!mounted) return
    ready.value = true
    timer = setInterval(() => { void refreshHealth(); void refreshWorkspaces().catch(() => {}) }, 5000)
  } catch (cause) {
    error.value = explain(cause)
  }
})

onBeforeUnmount(savePosition)

onUnmounted(() => {
  mounted = false
  clearTimeout(positionTimer)
  window.removeEventListener('scroll', schedulePosition)
  window.removeEventListener('pagehide', savePosition)
  window.removeEventListener('resize', onResize)
  window.removeEventListener('keydown', shortcuts)
  window.removeEventListener('beforeunload', protectNavigation)
  resizeObserver?.disconnect()
  clearInterval(timer)
  viewRequest?.abort()
  noteRequest?.abort()
})

async function register() {
  if (registering.value) return
  registering.value = true
  error.value = ''
  try {
    const workspace = await api<Workspace>('/api/workspaces', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-DevKnowledge-CSRF': csrf },
      body: JSON.stringify({ rootPath: rootPath.value.trim(), accessMode: registrationMode.value }),
    })
    rootPath.value = ''
    await refreshWorkspaces()
    await router.push({ name: 'knowledge', params: { workspaceId: workspace.workspaceId },
      query: route.query.new === '1' ? { new: '1' } : {} })
  } catch (cause) {
    error.value = explain(cause)
    void refreshHealth()
  } finally {
    registering.value = false
  }
}

async function loadTree(directory: string) {
  const request = viewRequest
  const params = new URLSearchParams(projectQuery())
  if (directory) params.set('directory', directory)
  const query = params.size ? '?' + params : ''
  const result = await api<{ entries: TreeEntry[] }>(
    '/api/workspaces/' + encodeURIComponent(workspaceId.value) + '/tree' + query,
    { signal: request?.signal },
  )
  if (request === viewRequest) {
    children.value = { ...children.value, [directory]: result.entries }
  }
}

watch([ready, workspaceId, projectId], async ([initialized, id, scope]) => {
  panel.value = undefined
  mutationNotice.value = ''
  project.value = undefined
  viewRequest?.abort()
  viewRequest = new AbortController()
  const request = viewRequest
  children.value = {}
  expanded.value = new Set()
  if (!initialized || !id) return
  error.value = ''
  try {
    if (scope) {
      const current = await getProject(scope, request.signal)
      if (request.signal.aborted) return
      project.value = current
    }
    await loadTree('')
  } catch (cause) {
    if (!request.signal.aborted) error.value = explain(cause)
  }
}, { immediate: true })

async function toggle(directory: string) {
  if (expanded.value.delete(directory)) return
  const request = viewRequest
  try {
    await loadTree(directory)
    if (request === viewRequest) expanded.value.add(directory)
  } catch (cause) {
    if (!request?.signal.aborted) error.value = explain(cause)
  }
}

function open(path: string) {
  return router.push({ name: 'knowledge', params: { workspaceId: workspaceId.value }, query: { ...projectQuery(), note: path } })
}

watch([ready, workspaceId, note, projectId, () => route.query.searchOpen], async ([initialized, id, path, scope, fromSearch]) => {
  authorizedTab.value = undefined
  if (visibleDocument && !visibleDocument.editing) visibleDocument.readScroll = window.scrollY
  visibleDocument = undefined
  savePosition()
  reading = undefined
  noteRequest?.abort()
  noteHTML.value = undefined
  setArticle()
  linkError.value = ''
  loadingNote.value = false
  if (!initialized || !id) return
  if (!path) {
    const prior = lastPath.get(id)
    if (!scope && prior && route.query.tree !== '1' && route.query.new !== '1') void open(prior)
    return
  }
  const request = new AbortController()
  noteRequest = request
  loadingNote.value = true
  try {
    const prepared = preparedNote
    preparedNote = undefined
    const existing = findTab(id, path)
    if (existing && (fromSearch || scope || existing.projectId !== scope || existing.document?.html === undefined)) {
      await refreshSearchTab(existing, request.signal, scope)
    }
    if (request.signal.aborted) return
    const item = await loadTab(id, path, request.signal,
      !scope && prepared?.workspaceId === id && prepared.relativePath === path ? prepared : undefined, scope)
    if (!request.signal.aborted) {
      if (path !== item.path) { await open(item.path); return }
      authorizedTab.value = item
      visibleDocument = item
      lastPath.set(id, path)
      const document = item.document
      if (!document) return
      if (document.html === undefined) document.html = (await fetchDocument(id, path, request.signal, scope)).html
      if (request.signal.aborted) return
      noteHTML.value = document.html
      loadingNote.value = false
      await nextTick()
      if (request.signal.aborted || !article.value) return
      setArticle(article.value)
      await decorateReader(article.value)
      if (request.signal.aborted) return
      if (item.editing) {
        editor.value?.focusSource(false)
      } else if (route.hash) {
        scrollToHeading(route.hash)
      } else if (item.readScroll !== undefined) {
        window.scrollTo({ top: item.readScroll })
      } else if (route.query.resume === '1') {
        const result = await getRecents().catch(() => undefined)
        if (request.signal.aborted) return
        const item = result?.recents.find(entry => entry.workspaceId === id && entry.relativePath === path && entry.available)
        if (item) restorePosition(item.position)
        else window.scrollTo({ top: 0 })
      } else {
        window.scrollTo({ top: 0 })
      }
      refreshOutline()
      if (!readOnlyReason.value) {
        try {
          await positionQueue
          if (request.signal.aborted) return
          await writeReading('opened', 'POST', { workspaceId: id, relativePath: path, projectId: scope })
          if (!request.signal.aborted) {
            reading = { workspaceId: id, relativePath: path, projectId: scope, saved: '' }
            savePosition()
          }
        } catch {
          // Reading remains available if the runtime stops accepting state writes.
        }
      }
    }
  } catch (cause) {
    if (!request.signal.aborted) linkError.value = explain(cause)
  } finally {
    if (!request.signal.aborted) loadingNote.value = false
  }
}, { immediate: true })

function scrollToHeading(hash: string) {
  if (!hash) return
  if (scrollTo(hash.slice(1))) linkError.value = ''
  else if (article.value) linkError.value = '找不到链接指向的标题。'
}

function jumpOutline(id: string) {
  scrollTo(id)
  void router.push({ path: route.path, query: route.query, hash: '#' + id })
}

watch(() => route.hash, scrollToHeading)

async function follow(event: MouseEvent) {
  const anchor = (event.target as Element).closest<HTMLAnchorElement>('a')
  if (!anchor) return
  if ('blockedLink' in anchor.dataset) {
    event.preventDefault()
    linkError.value = '链接不可访问。文档链接必须指向当前工作区内的 Markdown 文件。'
  } else if ('workspaceLink' in anchor.dataset || 'headingLink' in anchor.dataset) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    linkError.value = ''
    if ('headingLink' in anchor.dataset) {
      const hash = decodeURIComponent(anchor.hash)
      if (route.hash === hash) scrollToHeading(hash)
      else await router.push({ path: route.path, query: route.query, hash })
      return
    }
    const source = route.fullPath
    const target = new URL(anchor.href)
    const path = target.searchParams.get('note') ?? ''
    const id = workspaceId.value
    try {
      const scope = projectId.value
      let document
      if (scope) {
        try {
          document = await fetchDocument(id, path, undefined, scope)
          target.searchParams.set('projectId', scope)
        } catch (cause) {
          if (!(cause instanceof APIError && cause.code === 'E_PROJECT_SCOPE')) throw cause
          document = await fetchDocument(id, path)
        }
      } else {
        document = findTab(id, path)?.document ?? await fetchDocument(id, path)
      }
      if (source !== route.fullPath) return
      preparedNote = document
      await router.push(target.pathname + target.search + target.hash)
    } catch (cause) {
      if (source !== route.fullPath) return
      linkError.value = cause instanceof Error && cause.message === 'E_NOT_FOUND' ? '链接目标不存在。' : explain(cause)
    }
  }
}

function imageError(event: Event) {
  const image = event.target
  if (!(image instanceof HTMLImageElement) || !image.parentElement?.classList.contains('markdown-asset')) return
  image.hidden = true
  const message = image.nextElementSibling
  if (message instanceof HTMLElement) message.hidden = false
}

watch(main, element => {
  resizeObserver?.disconnect()
  if (element) {
    mainWidth.value = element.clientWidth
    resizeObserver?.observe(element)
  }
})

watch(() => [workspaces.value, readOnlyReason.value, tabs.length] as const, () => {
  for (const item of tabs) {
    const workspace = workspaces.value.find(candidate => candidate.workspaceId === item.id)
    const blocked = !!readOnlyReason.value || workspace?.accessMode !== 'read_write' || workspace.state !== 'active'
    if (item.blocked && !blocked) scheduleDraftAfterUnlock(item)
    item.blocked = blocked
  }
}, { immediate: true, flush: 'sync' })

function scheduleDraftAfterUnlock(item: EditorTab) {
  item.blocked = false
  scheduleDraft(item)
}

function openOverlay(kind: Overlay, item?: EditorTab, event?: Event) {
  if (!overlay.value) {
    const source = event?.currentTarget ?? document.activeElement
    opener = source instanceof HTMLElement ? source : undefined
  }
  overlayTab.value = item
  dialogError.value = ''
  destination.value = kind === 'copy' && item ? item.path.replace(/(\.[^.\/]+)$/, ' copy$1') : kind === 'new' && project.value?.binding?.directory ? project.value.binding.directory + '/' : ''
  overlay.value = kind
}

async function dismissOverlay(force = false) {
  if (busy.value && !force) return
  overlay.value = undefined
  overlayTab.value = undefined
  await nextTick()
  if (opener?.isConnected) opener.focus({ preventScroll: true })
  opener = undefined
}

function openPanel(kind: 'git' | 'trash', event: MouseEvent) {
  panelOpener = event.currentTarget as HTMLElement
  panel.value = kind
}

async function closePanel() {
  panel.value = undefined
  await nextTick()
  if (panelOpener?.isConnected) panelOpener.focus({ preventScroll: true })
  panelOpener = undefined
}

async function refreshTree() {
  const folders = Object.keys(children.value)
  await Promise.allSettled((folders.length ? folders : ['']).map(loadTree))
}

async function onRestored(result: MutationResult) {
  if (result.workspaceId !== workspaceId.value) return
  const cached = findTab(result.workspaceId, result.relativePath)
  if (cached && !cached.dirty && !cached.offer && !cached.conflict) removeTab(cached)
  await refreshTree()
}

function beginMutation(action: FileAction, item: EditorTab, event: MouseEvent) {
  fileAction.value = action
  const unresolved = item.dirty || item.offer || item.conflict || item.stages.length > 0
  openOverlay(unresolved ? 'resolve-mutation' : action, item, event)
  destination.value = item.path
}

async function resolveMutation(save: boolean) {
  const item = overlayTab.value
  if (!item || busy.value || !canMutate(fileAction.value)) return
  busy.value = true
  dialogError.value = ''
  try {
    if (save) {
      if (item.offer) restoreDraft(item)
      if (!(await saveTab(item))) {
        dialogError.value = item.persistenceError || 'Resolve the disk conflict before continuing.'
        return
      }
    } else {
      const disk = await fetchDocument(item.id, item.path, undefined, item.projectId)
      await discardTab(item)
      item.document = disk
      item.base = disk.revision
      item.source = disk.markdown
      noteHTML.value = disk.html
    }
    overlay.value = fileAction.value
    await nextTick()
    destinationInput.value?.focus()
  } catch (cause) { dialogError.value = report(cause) }
  finally { busy.value = false }
}

async function submitMutation() {
  const item = overlayTab.value
  const action = fileAction.value
  if (!item?.document || busy.value || !canMutate(action)) return
  const path = destination.value.trim()
  if (action === 'rename') {
    if (!path || path === item.path) return
    const targetTab = findTab(item.id, path)
    if (targetTab && (targetTab.dirty || targetTab.offer || targetTab.conflict || targetTab.uploading || targetTab.saving)) {
      dialogError.value = 'Resolve the edits in the destination tab before renaming.'
      return
    }
  }
  busy.value = true
  dialogError.value = ''
  const from = item.path
  const scope = item.projectId
  try {
    const params = { relativePath: from, expectedRevision: item.base, ...(scope ? { projectId: scope } : {}) }
    const endpoint = wsURL(item.id) + '/document'
    const result = action === 'rename'
      ? await api<MutationResult>(endpoint + '/rename', { method: 'POST', body: JSON.stringify({ ...params, newRelativePath: path }) })
      : await api<MutationResult>(endpoint + '?' + new URLSearchParams(params), { method: 'DELETE' })
    const current = workspaceId.value === item.id && note.value === from && projectId.value === scope
    await dismissOverlay(true)
    if (action === 'rename') {
      rekeyTab(item, result.relativePath, result.revision, result.pathKey, result.indexState)
      if (current) await router.replace({ name: 'knowledge', params: { workspaceId: item.id },
        query: { ...projectQuery(), note: result.relativePath }, hash: route.hash })
    } else await finishClose(item)
    if (workspaceId.value === item.id) {
      const completed = action === 'rename' ? 'Note renamed.' : 'Note moved to Trash.'
      mutationNotice.value = completed + (result.indexState === 'pending_reindex' ? ' Index update is pending.' : '')
      await refreshTree()
    }
  } catch (cause) { dialogError.value = report(cause) }
  finally { busy.value = false }
}

watch([ready, workspaceId, () => route.query.new], ([initialized, id, create]) => {
  if (initialized && id && create === '1' && canCreate.value) {
    openOverlay('new')
    void router.replace({ path: route.path, query: { ...projectQuery(), ...(note.value ? { note: note.value } : { tree: '1' }) } })
  }
}, { immediate: true })

async function changeMode() {
  const selected = active.value
  if (!selected || readOnlyReason.value) return
  try {
    await api<Workspace>(wsURL(selected.workspaceId), { method: 'PATCH', body: JSON.stringify({
      accessMode: selected.accessMode === 'read_write' ? 'read_only' : 'read_write',
    }) })
    await refreshWorkspaces()
    if (route.query.new === '1' && canCreate.value) openOverlay('new')
  } catch (cause) { error.value = report(cause) }
}

function startEdit(item: EditorTab) {
  if (!canEdit.value || item.offer) return
  savePosition()
  item.readScroll = window.scrollY
  item.editing = true
  item.layout = 'source'
  void nextTick(() => editor.value?.focusSource())
}

async function returnToRead(item: EditorTab) {
  if (item.dirty || item.conflict) return
  try {
    const disk = await fetchDocument(item.id, item.path, undefined, item.projectId)
    if (tab.value !== item || item.dirty) return
    item.document = disk
    item.source = disk.markdown
    item.base = disk.revision
    item.editing = false
    noteHTML.value = disk.html
    await nextTick()
    if (article.value) {
      setArticle(article.value)
      await decorateReader(article.value)
      window.scrollTo({ top: item.readScroll ?? 0 })
    }
  } catch (cause) { item.persistenceError = report(cause) }
}

function setLayout(item: EditorTab, layout: Layout) {
  item.layout = layout
  if (layout === 'source') void nextTick(() => editor.value?.focusSource())
}

function recover(item: EditorTab) {
  restoreDraft(item)
  void nextTick(() => editor.value?.focusSource())
}

async function compare(item: EditorTab, event: Event) {
  openOverlay('compare', item, event)
  comparedSource.value = item.offer?.source ?? item.source
  comparedDisk.value = undefined
  busy.value = true
  try { comparedDisk.value = (await fetchDocument(item.id, item.path, undefined, item.projectId)).markdown }
  catch (cause) { if (!(cause instanceof APIError && cause.code === 'E_NOT_FOUND')) dialogError.value = report(cause) }
  finally { busy.value = false }
}

async function closeTab(item: EditorTab, event: Event) {
  if (item.dirty || item.conflict || item.offer) openOverlay('close', item, event)
  else await finishClose(item)
}

async function finishClose(item: EditorTab) {
  const showing = tab.value === item
  removeTab(item)
  if (!showing) return
  const next = workspaceTabs.value.at(-1)
  if (next) await open(next.path)
  else await router.push({ name: 'knowledge', params: { workspaceId: item.id }, query: { ...projectQuery(), tree: '1' } })
}

async function dialogSave() {
  const item = overlayTab.value
  if (!item || !canSave.value) return
  busy.value = true
  dialogError.value = ''
  try {
    if (item.offer) recover(item)
    if (await saveTab(item)) {
      await dismissOverlay(true)
      await finishClose(item)
    } else dialogError.value = item.persistenceError || 'The latest buffer is still open. Resolve any conflict before closing.'
  } finally { busy.value = false }
}

async function confirmDiscard() {
  const item = overlayTab.value
  if (!item || busy.value) return
  const closing = overlay.value === 'close'
  busy.value = true
  dialogError.value = ''
  try {
    await discardTab(item)
    if (closing) {
      await dismissOverlay(true)
      await finishClose(item)
      return
    }
    const id = item.id
    const path = item.path
    await dismissOverlay(true)
    removeTab(item)
    if (tab.value || workspaceId.value !== id || note.value !== path) return
    await router.replace({ name: 'knowledge', params: { workspaceId: id }, query: { ...projectQuery(), tree: '1' } })
    try { preparedNote = await fetchDocument(id, path, undefined, projectId.value); await open(path) }
    catch (cause) { if (!(cause instanceof APIError && cause.code === 'E_NOT_FOUND')) error.value = report(cause) }
  } catch (cause) { dialogError.value = report(cause) }
  finally { busy.value = false }
}

async function submitDestination() {
  if (busy.value || !destination.value.trim() || !canCreate.value) return
  busy.value = true
  dialogError.value = ''
  const path = destination.value.trim()
  const id = workspaceId.value
  try {
    const created = overlay.value === 'copy' && overlayTab.value
      ? await saveCopy(overlayTab.value, path)
      : await api<DocumentData>(wsURL(id) + '/document', { method: 'POST', body: JSON.stringify({ relativePath: path, ...projectQuery() }) })
    const document = await fetchDocument(id, created.relativePath, undefined, projectId.value)
    const item = await loadTab(id, created.relativePath, undefined, document, projectId.value)
    await dismissOverlay(true)
    await open(item.path)
    startEdit(item)
    await Promise.all(Object.keys(children.value).map(loadTree)).catch(() => {})
  } catch (cause) { dialogError.value = report(cause) }
  finally { busy.value = false }
}

async function addImages(files: File[]) {
  const item = tab.value
  if (!item || !canEdit.value || item.uploading) return
  item.uploading = true
  item.persistenceError = ''
  try {
    for (const file of files) {
      if (file.size > 10 * 1024 * 1024 || (file.type && !['image/png', 'image/jpeg', 'image/webp'].includes(file.type))) {
        throw new APIError('E_IMAGE_UNSUPPORTED', 422)
      }
      const form = new FormData()
      form.set('relativePath', item.path)
      if (item.projectId) form.set('projectId', item.projectId)
      const extension = file.type === 'image/jpeg' ? 'jpg' : file.type.split('/').at(-1)
      form.set('image', file, /\.(png|jpe?g|webp)$/i.test(file.name) || !extension ? file.name : 'clipboard.' + extension)
      const image = await api<{ stageId: string; relativePath: string }>(wsURL(item.id) + '/staged-images', { method: 'POST', body: form })
      const insert = `![Image](${image.relativePath})`
      const head = item.source.slice(0, item.start)
      const tail = item.source.slice(item.end)
      item.stages.push(image.stageId)
      updateSource(item, head + insert + tail)
      item.start = item.end = head.length + insert.length
      if (tab.value === item) await nextTick(() => editor.value?.focusSource())
    }
  } catch (cause) { item.persistenceError = report(cause) }
  finally { item.uploading = false; if (uploadInput.value) uploadInput.value.value = '' }
}

async function refreshIndex(item: EditorTab) {
  try {
    const disk = await fetchDocument(item.id, item.path, undefined, item.projectId)
    if (item.document) item.document.indexState = disk.indexState
    item.notice = disk.indexState ? '' : 'Index is current.'
  } catch (cause) { item.persistenceError = report(cause) }
}

function shortcuts(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    const item = tab.value
    if (item?.editing) {
      event.preventDefault()
      if (canSave.value && !document.querySelector('dialog[open]')) void saveTab(item)
    }
  } else if (event.key === 'Escape' && !document.querySelector('dialog[open]')) {
    if (temporaryOutline.value) { temporaryOutline.value = false; document.getElementById('toggle-outline')?.focus() }
    else if (temporaryTree.value) { temporaryTree.value = false; document.getElementById('toggle-tree')?.focus() }
  }
}

function protectNavigation(event: BeforeUnloadEvent) {
  if (tabs.some(item => item.dirty && item.edit > item.persistedEdit)) {
    event.preventDefault()
    event.returnValue = true
  }
}
</script>

<template>
  <section class="knowledge">
    <div class="section-heading">
      <h1>工作区</h1>
      <RouterLink v-if="workspaceId" to="/knowledge">全部工作区</RouterLink>
    </div>
    <p v-if="readOnlyReason" class="notice" role="status">{{ readOnlyReason }}</p>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>

    <div v-if="!workspaceId" class="workspace-home">
      <form class="status-card workspace-form" @submit.prevent="register">
        <h2>注册 Markdown 文件夹</h2>
        <label for="workspace-root">本地文件夹绝对路径</label>
        <input id="workspace-root" v-model="rootPath" required spellcheck="false" autocomplete="off">
        <label for="registration-mode">Access mode</label>
        <select id="registration-mode" v-model="registrationMode"><option value="read_only">Read-only</option><option value="read_write">Read and write</option></select>
        <button type="submit" :disabled="!ready || !!readOnlyReason || registering || !rootPath.trim()">
          {{ registering ? '正在注册' : '注册工作区' }}
        </button>
      </form>
      <ul v-if="workspaces.length" class="workspace-list">
        <li v-for="item in workspaces" :key="item.workspaceId">
          <RouterLink :to="{ name: 'knowledge', params: { workspaceId: item.workspaceId }, query: route.query.new === '1' ? { new: '1' } : {} }">{{ item.displayName }}</RouterLink>
          <small>{{ item.state === 'active' ? (item.accessMode === 'read_only' ? '只读' : '读写') : '目录不可用' }}</small>
        </li>
      </ul>
      <p v-else-if="ready">还没有注册的工作区。</p>
    </div>

    <template v-else>
      <div class="reader-controls">
        <button id="toggle-tree" type="button" :aria-expanded="showTree" aria-controls="reader-tree" @click="toggleTree">目录树</button>
        <button id="toggle-outline" v-if="headings.length && !previewOpen" type="button" :aria-expanded="showOutline" aria-controls="reader-outline" @click="toggleOutline">标题大纲</button>
        <SearchLauncher :workspace-id="workspaceId" :project-id="projectId" :workspaces="workspaces" />
        <button type="button" :disabled="!canCreate" @click="openOverlay('new', undefined, $event)">New Note</button>
        <RouterLink v-if="project" :to="{ name: 'project', params: { projectId } }">{{ project.name }}</RouterLink>
        <RouterLink v-if="projectId && note && tab" :to="{ name: 'knowledge', params: { workspaceId }, query: { note } }">Open in Personal Knowledge</RouterLink>
        <button v-if="active && !projectId" type="button" :disabled="!!readOnlyReason" @click="changeMode">{{ active.accessMode === 'read_only' ? 'Enable Writing' : 'Set Read-only' }}</button>
        <button v-if="active && !projectId" type="button" @click="openPanel('trash', $event)">Trash</button>
        <button v-if="active && !projectId" type="button" @click="openPanel('git', $event)">Git</button>
      </div>
      <p v-if="mutationNotice" class="notice" role="status">{{ mutationNotice }}</p>
      <p v-if="active?.accessMode === 'read_only' && !readOnlyReason" class="notice" role="status">Workspace is read-only. Editing buffers remain open.</p>
      <p v-else-if="canEdit && !canCreate" class="notice" role="status">Drafts are available. This workspace does not support safe file publication.</p>
      <div class="reader-layout" :class="{ 'with-tree': showTree, 'with-outline': showOutline }">
      <aside v-if="showTree" id="reader-tree" class="reader-sidebar" aria-label="目录树">
        <h2>{{ project?.name ?? active?.displayName ?? '目录树' }}</h2>
        <WorkspaceTree directory="" :children="children" :expanded="expanded" :selected="note" @toggle="toggle" @open="open" />
        <p v-if="children['']?.length === 0">没有可阅读的 Markdown 文件。</p>
      </aside>
      <div ref="main" class="reader-content" :class="{ 'editing-content': tab?.editing }">
        <nav v-if="workspaceTabs.length" class="document-tabs" aria-label="Open documents">
          <div v-for="item in workspaceTabs" :key="item.path" class="document-tab" :class="{ 'active-tab': tab === item }">
            <button type="button" :aria-current="tab === item ? 'page' : undefined" :title="item.path" @click="open(item.path)">{{ item.path }}<span v-if="item.dirty || item.conflict" aria-label="Unsaved"> •</span></button>
            <button type="button" :aria-label="'Close ' + item.path" :disabled="item.uploading || item.saving" @click="closeTab(item, $event)">×</button>
          </div>
        </nav>
        <p v-if="note" class="note-path">{{ note }}</p>
        <p v-if="linkError" class="notice" role="alert">{{ linkError }}</p>
        <p v-if="loadingNote" role="status">正在读取文档…</p>
        <template v-if="tab">
          <div v-if="tab.offer" class="editor-notice notice" role="status">
            <span>A saved draft is available.</span>
            <button type="button" @click="recover(tab)">Restore Draft</button>
            <button type="button" @click="compare(tab, $event)">Compare</button>
            <button type="button" :disabled="!canEdit" @click="openOverlay('discard', tab, $event)">Discard Draft</button>
          </div>
          <div v-if="tab.conflict" class="editor-notice notice" role="status">
            <strong>Conflict</strong>
            <button type="button" @click="compare(tab, $event)">Compare with Disk</button>
            <button type="button" :disabled="!canCreate" @click="openOverlay('copy', tab, $event)">Save as Copy</button>
            <button type="button" :disabled="!canEdit" @click="openOverlay('discard', tab, $event)">Discard and Reload</button>
          </div>
          <p v-if="tab.persistenceError" class="notice" role="alert">{{ tab.persistenceError }}</p>
          <p v-if="tab.notice" role="status">{{ tab.notice }}</p>
          <div v-if="tab.document" class="document-actions" aria-label="Document actions">
            <button type="button" :disabled="!canMutate('rename') || !mutationReady(tab)" @click="beginMutation('rename', tab, $event)">Rename</button>
            <button type="button" :disabled="!canMutate('delete') || !mutationReady(tab)" @click="beginMutation('delete', tab, $event)">Move to Trash</button>
          </div>
          <div v-if="tab.document?.indexState === 'pending_reindex'" class="editor-notice notice" role="status">
            <span>Saved · Index pending</span><button type="button" @click="refreshIndex(tab)">Refresh Index Status</button>
          </div>
          <p v-if="tab.document?.indexState === 'recovery_required'" class="notice" role="status">The save journal requires recovery.</p>
          <div v-if="tab.editing" class="editor-toolbar" aria-label="Editor controls">
            <button type="button" :disabled="!canSave || !tab.dirty || tab.conflict || tab.saving || tab.uploading" @click="saveTab(tab)">Save <kbd>Ctrl+S</kbd></button>
            <button type="button" :disabled="!canEdit || tab.uploading" @click="uploadInput?.click()">Add Image</button>
            <input ref="uploadInput" type="file" accept="image/png,image/jpeg,image/webp" multiple hidden @change="addImages(Array.from(($event.target as HTMLInputElement).files ?? []))">
            <button v-if="tab.layout === 'source'" type="button" @click="setLayout(tab, 'right')">Preview</button>
            <template v-else>
              <button type="button" :aria-pressed="tab.layout === 'right'" @click="setLayout(tab, 'right')">Right Preview</button>
              <button type="button" :aria-pressed="tab.layout === 'full'" @click="setLayout(tab, 'full')">Full Preview</button>
              <button type="button" :aria-pressed="tab.layout === 'split'" @click="setLayout(tab, 'split')">Side by Side</button>
              <button type="button" @click="setLayout(tab, 'source')">{{ effectiveLayout === 'full' ? 'Return to Source' : 'Close Preview' }}</button>
            </template>
            <button type="button" :disabled="tab.dirty || tab.conflict" @click="returnToRead(tab)">Read</button>
            <span class="editor-state" role="status">{{ tab.uploading ? 'Staging image…' : tab.saving ? 'Saving…' : tab.conflict ? 'Conflict' : tab.dirty ? 'Unsaved' : 'Saved' }}</span>
          </div>
          <button v-else-if="!tab.offer" class="edit-action" type="button" :disabled="!canEdit" @click="startEdit(tab)">Edit</button>
          <EditorPane v-if="tab.editing" :key="tab.id + '/' + tab.path" ref="editor" :tab="tab" :layout="effectiveLayout"
            @files="addImages" @link="follow" @image-error="imageError" />
        </template>
        <article v-if="noteHTML !== undefined" v-show="!tab?.editing" ref="article" class="markdown" @click="follow" @error.capture="imageError" v-html="noteHTML"></article>
        <p v-if="!note">从目录树打开一个 Markdown 文件。</p>
      </div>
      <nav v-if="showOutline" id="reader-outline" class="reader-outline" aria-label="标题大纲">
        <h2>标题大纲</h2>
        <ul>
          <li v-for="heading in headings" :key="heading.id" :class="'outline-level-' + heading.level">
            <a :href="'#' + encodeURIComponent(heading.id)"
              :aria-current="currentHeading === heading.id ? 'location' : undefined"
              @click.prevent="jumpOutline(heading.id)">{{ heading.label }}</a>
          </li>
        </ul>
      </nav>
      </div>
    </template>
    <WorkspacePanel v-if="panel" :kind="panel" :workspace-id="workspaceId" :can-restore="canMutate('restore')"
      :write-reason="readOnlyReason || (active?.accessMode === 'read_only' ? 'Workspace is read-only.' : undefined)"
      @cancel="closePanel" @restored="onRestored" />
    <WorkbenchDialog v-if="overlay" :key="overlay" :title="dialogTitle" @cancel="dismissOverlay()">
      <p v-if="dialogError" class="notice" role="alert">{{ dialogError }}</p>
      <form v-if="overlay === 'new' || overlay === 'copy'" class="dialog-form" @submit.prevent="submitDestination">
        <label for="note-destination">Workspace-relative Markdown filename</label>
        <input id="note-destination" v-model="destination" placeholder="Note.md" required autofocus spellcheck="false" autocomplete="off">
        <div class="dialog-actions"><button type="submit" :disabled="busy || !destination.trim()">{{ overlay === 'copy' ? 'Save Copy' : 'Create Note' }}</button><button type="button" @click="dismissOverlay()">Cancel</button></div>
      </form>
      <template v-else-if="overlay === 'close' || overlay === 'discard'">
        <p>{{ overlayTab?.path }}</p>
        <p>{{ overlay === 'close' ? 'This tab has changes that have not been saved to the document.' : 'This clears the local draft and loads the current disk version if it exists.' }}</p>
        <div class="dialog-actions">
          <button v-if="overlay === 'close'" type="button" :disabled="busy || !canSave || overlayTab?.conflict" @click="dialogSave">Save and Close</button>
          <button type="button" :disabled="busy || !canEdit" @click="confirmDiscard">Discard Changes</button>
          <button type="button" autofocus :disabled="busy" @click="dismissOverlay()">Cancel</button>
        </div>
      </template>
      <template v-else-if="overlay === 'resolve-mutation'">
        <p>Save or discard changes to {{ overlayTab?.path }} before {{ fileAction === 'rename' ? 'renaming it' : 'moving it to Trash' }}.</p>
        <div class="dialog-actions">
          <button type="button" :disabled="busy || !canSave || overlayTab?.conflict" @click="resolveMutation(true)">Save</button>
          <button type="button" :disabled="busy || !canMutate(fileAction)" @click="resolveMutation(false)">Discard Changes</button>
          <button type="button" autofocus :disabled="busy" @click="dismissOverlay()">Cancel</button>
        </div>
      </template>
      <form v-else-if="overlay === 'rename'" class="dialog-form" @submit.prevent="submitMutation">
        <label for="rename-destination">New workspace-relative Markdown filename</label>
        <input id="rename-destination" ref="destinationInput" v-model="destination" required autofocus spellcheck="false" autocomplete="off">
        <div class="dialog-actions">
          <button type="submit" :disabled="busy || !canMutate('rename') || !destination.trim() || destination.trim() === overlayTab?.path">Rename Note</button>
          <button type="button" :disabled="busy" @click="dismissOverlay()">Cancel</button>
        </div>
      </form>
      <template v-else-if="overlay === 'delete'">
        <p>Move <strong>{{ overlayTab?.path }}</strong> to this workspace's Trash?</p>
        <div class="dialog-actions">
          <button type="button" :disabled="busy || !canMutate('delete')" @click="submitMutation">Confirm Move to Trash</button>
          <button type="button" autofocus :disabled="busy" @click="dismissOverlay()">Cancel</button>
        </div>
      </template>
      <template v-else-if="overlay === 'compare'">
        <p v-if="busy" role="status">Loading disk version…</p>
        <div v-else class="compare-grid">
          <section><h3>Local draft</h3><pre>{{ comparedSource }}</pre></section>
          <section><h3>On disk</h3><pre v-if="comparedDisk !== undefined">{{ comparedDisk }}</pre><p v-else>The disk version is unavailable.</p></section>
        </div>
      </template>
    </WorkbenchDialog>
  </section>
</template>
