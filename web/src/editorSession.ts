import { reactive } from 'vue'

export interface Workspace {
  workspaceId: string
  displayName: string
  state: 'active' | 'unavailable'
  accessMode: 'read_only' | 'read_write'
  capabilities: string[]
}

export interface DocumentData {
  workspaceId: string
  relativePath: string
  pathKey: string | null
  markdown: string
  html?: string
  revision: string
  capabilities: string[]
  draftAvailable: boolean
  draftVersion: number
  indexState?: string
}

interface Draft { source: string; baseRevision: string; stagedImages: string[] | null }
interface DraftState { draftVersion: number; draft: Draft | null }
export type Layout = 'source' | 'right' | 'full' | 'split'

export class APIError extends Error {
  constructor(public code: string, public status: number, public revision?: string,
    public currentHash?: string, public trashHash?: string) { super(code) }
}

let session: Promise<string> | undefined
export function localSession() {
  return session ??= fetch('/api/session', { cache: 'no-store' }).then(async response => {
    if (!response.ok) throw new Error('E_SESSION')
    return (await response.json() as { csrf: string }).csrf
  }).catch(error => { session = undefined; throw error })
}

export async function api<T>(url: string, init: RequestInit = {}): Promise<T> {
  const csrf = await localSession()
  const headers = new Headers(init.headers)
  if (init.method && init.method !== 'GET') headers.set('X-DevKnowledge-CSRF', csrf)
  if (typeof init.body === 'string') headers.set('Content-Type', 'application/json')
  const response = await fetch(url, { cache: 'no-store', ...init, headers })
  const body = await response.json()
  if (!response.ok) {
    if (body.error?.code === 'E_SESSION' || body.error?.code === 'E_CSRF') session = undefined
    throw new APIError(body.error?.code ?? 'E_IO', response.status, body.error?.revision, body.error?.currentHash, body.error?.trashHash)
  }
  return body as T
}

export const wsURL = (id: string) => '/api/workspaces/' + encodeURIComponent(id)
const queryPath = (path: string, projectId?: string) => new URLSearchParams({ relativePath: path, ...(projectId ? {projectId} : {}) })
export const fetchDocument = (id: string, path: string, signal?: AbortSignal, projectId?: string) =>
  api<DocumentData>(wsURL(id) + '/document?' + queryPath(path,projectId), { signal })

export interface EditorTab {
  id: string
  path: string
  projectId?: string
  document?: DocumentData
  source: string
  base: string
  version: number
  stages: string[]
  offer?: Draft
  editing: boolean
  dirty: boolean
  conflict: boolean
  saving: boolean
  uploading: boolean
  persistenceError: string
  notice: string
  blocked: boolean
  edit: number
  persistedEdit: number
  layout: Layout
  start: number
  end: number
  sourceScroll: number
  previewScroll: number
  readScroll?: number
}

export const tabs = reactive<EditorTab[]>([])
export const lastPath = new Map<string, string>()
export function findTab(id: string, path: string) { return tabs.find(tab => tab.id === id && tab.path === path) }

export async function refreshSearchTab(tab: EditorTab, signal: AbortSignal, projectId?: string) {
  const base = tab.base
  const stillCurrent = () => !signal.aborted && !tab.saving && tab.base === base
  let disk: DocumentData
  try {
    disk = await fetchDocument(tab.id, tab.path, signal, projectId)
  } catch (error) {
    if (signal.aborted) return
    if (error instanceof APIError && error.code === 'E_NOT_FOUND' && tab.dirty) {
      tab.projectId = projectId
      if (stillCurrent()) tab.conflict = true
      return
    }
    if (!projectId && !stillCurrent()) return
    throw error
  }
  if (signal.aborted) return
  tab.projectId = projectId
  if (!stillCurrent()) return
  const preserveBuffer = () => tab.dirty || tab.conflict || tab.uploading
  if (preserveBuffer()) {
    if (tab.dirty && disk.revision !== base) tab.conflict = true
    return
  }
  const saved = disk.draftAvailable
    ? await api<DraftState>(wsURL(tab.id) + '/draft?' + queryPath(tab.path,projectId), { signal }) : undefined
  if (!stillCurrent()) return
  if (preserveBuffer()) {
    if (tab.dirty && disk.revision !== base) tab.conflict = true
    return
  }
  tab.document = disk
  tab.source = disk.markdown
  tab.base = disk.revision
  tab.version = saved?.draftVersion ?? disk.draftVersion
  tab.offer = saved?.draft ?? undefined
  if (tab.offer) tab.editing = false
}

export async function loadTab(id: string, path: string, signal?: AbortSignal, prepared?: DocumentData, projectId?: string) {
  const existing = findTab(id, path)
  if (existing) return existing
  let document = prepared
  let missing: unknown
  if (!document) {
    try { document = await fetchDocument(id, path, signal,projectId) } catch (error) {
      if (!(error instanceof APIError) || error.code !== 'E_NOT_FOUND') throw error
      missing = error
    }
  }
  if (document?.pathKey) {
    const same = tabs.find(tab => tab.id === id && tab.document?.pathKey === document!.pathKey)
    if (same) return same
  }
  const saved = document?.draftAvailable || !document
    ? await api<DraftState>(wsURL(id) + '/draft?' + queryPath(path,projectId), { signal }) : undefined
  if (!document && !saved?.draft) throw missing
  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  const loaded = findTab(id, path)
  if (loaded) return loaded
  const tab = reactive<EditorTab>({ id, path, projectId,document, source: document?.markdown ?? '', base: document?.revision ?? '',
    version: saved?.draftVersion ?? document?.draftVersion ?? 0, stages: [], offer: saved?.draft ?? undefined,
    editing: false, dirty: false, conflict: false, saving: false, uploading: false, persistenceError: '', notice: '',
    blocked: false, edit: 0, persistedEdit: 0, layout: 'source', start: 0, end: 0, sourceScroll: 0, previewScroll: 0 })
  tabs.push(tab)
  return tab
}

const lanes = new WeakMap<EditorTab, Promise<unknown>>()
const delays = new WeakMap<EditorTab, ReturnType<typeof setTimeout>>()
function serialize<T>(tab: EditorTab, action: () => Promise<T>): Promise<T> {
  const next = (lanes.get(tab) ?? Promise.resolve()).then(action, action)
  lanes.set(tab, next)
  return next
}

function cancelAutosave(tab: EditorTab) { clearTimeout(delays.get(tab)); delays.delete(tab) }
export function removeTab(tab: EditorTab) {
  cancelAutosave(tab)
  const index = tabs.indexOf(tab)
  if (index !== -1) tabs.splice(index, 1)
  if (lastPath.get(tab.id) === tab.path) lastPath.delete(tab.id)
}

export function stageReference(source: string, stage: string) {
  if (!/^[0-7][0-9A-HJKMNP-TV-Z]{25}$/.test(stage)) return undefined
  return source.match(new RegExp('assets/image-' + stage.toLowerCase() + '\\.(png|jpg|webp)\\b'))?.[0]
}

function stagedFor(source: string, stageIds: string[]) { return stageIds.filter(stage => stageReference(source, stage)) }
function snapshot(tab: EditorTab) { return { source: tab.source, base: tab.base, edit: tab.edit, stages: stagedFor(tab.source, tab.stages) } }

async function writeDraft(tab: EditorTab, draft = snapshot(tab), force = false) {
  if (!force && (tab.blocked || !tab.dirty || draft.edit <= tab.persistedEdit)) return
  const saved = await api<DraftState>(wsURL(tab.id) + '/draft', {
    method: 'PUT', body: JSON.stringify({ relativePath: tab.path, projectId:tab.projectId,source: draft.source, baseRevision: draft.base,
      expectedDraftVersion: tab.version, stagedImages: draft.stages }),
  })
  tab.version = saved.draftVersion
  tab.persistedEdit = draft.edit
}

export function scheduleDraft(tab: EditorTab) {
  cancelAutosave(tab)
  if (tab.blocked || !tab.dirty) return
  delays.set(tab, setTimeout(() => {
    delays.delete(tab)
    void serialize(tab, () => writeDraft(tab)).catch(error => { tab.persistenceError = report(error) })
  }, 650))
}

export function updateSource(tab: EditorTab, source: string) {
  if (tab.source === source) return
  tab.source = source
  tab.edit++
  tab.dirty = true
  tab.notice = ''
  scheduleDraft(tab)
}

export function restoreDraft(tab: EditorTab) {
  const draft = tab.offer
  if (!draft) return
  tab.offer = undefined
  tab.source = draft.source
  tab.base = draft.baseRevision
  tab.stages = draft.stagedImages ?? []
  tab.edit++
  tab.persistedEdit = tab.edit
  tab.editing = true
  tab.layout = 'source'
  tab.dirty = true
  tab.conflict = tab.document?.revision !== draft.baseRevision
}

export async function saveTab(tab: EditorTab) {
  if (tab.blocked || tab.conflict || !tab.dirty || tab.saving || tab.uploading) return false
  tab.saving = true
  cancelAutosave(tab)
  try {
    await serialize(tab, async () => {
      const draft = snapshot(tab)
      const saved = await api<DocumentData>(wsURL(tab.id) + '/document', {
        method: 'PUT', body: JSON.stringify({ relativePath: tab.path, projectId:tab.projectId,markdown: draft.source,
          expectedRevision: draft.base, draftVersion: tab.version, stagedImages: draft.stages }),
      })
      tab.base = saved.revision
      tab.version = saved.draftVersion
      tab.document = saved
      tab.stages = tab.stages.filter(stage => !draft.stages.includes(stage))
      tab.dirty = tab.edit !== draft.edit
      tab.persistedEdit = draft.edit
      tab.persistenceError = ''
      if (tab.dirty) scheduleDraft(tab)
    })
    return !tab.dirty
  } catch (error) {
    if (error instanceof APIError && error.code === 'E_REVISION_CONFLICT') tab.conflict = true
    tab.persistenceError = report(error)
    scheduleDraft(tab)
    return false
  } finally { tab.saving = false }
}

export async function discardTab(tab: EditorTab) {
  cancelAutosave(tab)
  await serialize(tab, async () => {
    const query = queryPath(tab.path,tab.projectId)
    query.set('expectedDraftVersion', String(tab.version))
    const result = await api<DraftState>(wsURL(tab.id) + '/draft?' + query, { method: 'DELETE' })
    tab.version = result.draftVersion
    tab.offer = undefined
    tab.dirty = false
    tab.conflict = false
    tab.stages = []
    tab.persistenceError = ''
  })
}

export function rekeyTab(tab: EditorTab, path: string, revision: string, pathKey: string | null, indexState: string) {
  const previous = tab.path
  const cached = findTab(tab.id, path)
  if (cached && cached !== tab) removeTab(cached)
  tab.path = path
  tab.base = revision
  if (tab.document) tab.document = { ...tab.document, relativePath: path, revision,
    draftVersion: 0, draftAvailable: false, pathKey, html: undefined, indexState }
  // The new path has its own persisted draft version. It is refreshed with
  // the disk document before an edit can be submitted at that path.
  tab.version = 0
  tab.persistedEdit = tab.edit
  if (lastPath.get(tab.id) === previous) lastPath.set(tab.id, path)
}

export async function saveCopy(tab: EditorTab, path: string) {
  cancelAutosave(tab)
  return serialize(tab, async () => {
    await writeDraft(tab, snapshot(tab), true)
    return api<DocumentData>(wsURL(tab.id) + '/document', { method: 'POST', body: JSON.stringify({
      relativePath: path, sourceRelativePath: tab.path, projectId:tab.projectId,draftVersion: tab.version,
    }) })
  })
}

const errors: Record<string, string> = {
  E_PROJECT_SCOPE:'This document or directory is outside the current project binding.',
  E_PROJECT_REVISION_CONFLICT:'The project or rules changed. Reload the latest revision before saving.',
  E_PROJECT_INVALID:'Enter a valid project name and metadata.',
  E_DB_UNAVAILABLE: 'MySQL unavailable. Your buffer remains open. Saving and autosave are paused.',
  E_SCHEMA_PENDING: 'Database migrations pending. Your buffer remains open. Saving and autosave are paused.',
  E_WORKSPACE_READ_ONLY: 'Workspace is read-only. Your buffer remains open.',
  E_REVISION_CONFLICT: 'The disk version changed or was removed. Your edits are preserved.',
  E_DRAFT_VERSION_CONFLICT: 'The stored draft changed. Your current buffer is still open.',
  E_IMAGE_UNSUPPORTED: 'Choose a static PNG, JPEG, or WebP up to 10 MiB and 4096 pixels per side.',
  E_ASSET_COLLISION: 'An image name is already in use. Files and draft were preserved.',
  E_COPY_IMAGE_MISMATCH: 'The destination changes a local image reference. Choose another folder.',
  E_DRAFT_UNAVAILABLE: 'Resolve the saved draft before moving this note.',
  E_OPERATION_PENDING: 'A previous file operation is awaiting recovery. Refresh and try again.',
  E_TRASH_INVALID: 'The Trash entry could not be verified.',
  E_DURABILITY_UNVERIFIED: 'Safe publication is unavailable for this file. Your edits are preserved.',
  E_NOT_FOUND: 'The document is missing.',
  E_PATH_INVALID: 'Choose a valid workspace-relative Markdown filename.',
}
export function report(error: unknown) {
  const code = error instanceof APIError ? error.code : ''
  return errors[code] ?? (code ? `Operation failed (${code}).` : 'Operation failed. Please retry.')
}
