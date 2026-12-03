<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { api, report, stageReference, updateSource, wsURL, type EditorTab, type Layout } from './editorSession'
import { decorateReader } from './readerContent'

const props = defineProps<{ tab: EditorTab; layout: Layout }>()
const emit = defineEmits<{ files: [files: File[]]; link: [event: MouseEvent]; imageError: [event: Event] }>()
const textarea = ref<HTMLTextAreaElement>()
const preview = ref<HTMLElement>()
const article = ref<HTMLElement>()
const previewHTML = ref('')
const previewError = ref('')
const sourceVisible = computed(() => props.layout !== 'full')
let request: AbortController | undefined
let delay: ReturnType<typeof setTimeout> | undefined

function remember() {
  const field = textarea.value
  if (!field || !sourceVisible.value) return
  Object.assign(props.tab, { start: field.selectionStart, end: field.selectionEnd, sourceScroll: field.scrollTop })
}

function focusSource(focus = true) {
  const field = textarea.value
  if (!field || !sourceVisible.value) return
  if (focus) field.focus({ preventScroll: true })
  field.setSelectionRange(props.tab.start, props.tab.end)
  field.scrollTop = props.tab.sourceScroll
}

function stagedPreview(html: string) {
  const template = document.createElement('template')
  template.innerHTML = html
  const path = props.tab.path
  const routes = wsURL(props.tab.id)
  const directory = path.split('/').slice(0, -1).join('/')
  const staged = new Map(props.tab.stages.flatMap(id => {
    const ref = stageReference(props.tab.source, id)
    return ref ? [[directory ? directory + '/' + ref : ref, id] as const] : []
  }))
  for (const asset of Array.from(template.content.querySelectorAll<HTMLImageElement>('.markdown-asset img'))) {
    const address = new URL(asset.getAttribute('src') ?? '', location.origin)
    if (address.origin !== location.origin || address.pathname !== routes + '/image' || address.searchParams.get('notePath') !== path) continue
    const id = staged.get(address.searchParams.get('relativePath') ?? '')
    if (id) asset.setAttribute('src', routes + '/staged-images/' + encodeURIComponent(id) + '?' + new URLSearchParams({ notePath: path,
      ...(props.tab.projectId ? {projectId:props.tab.projectId} : {}) }))
  }
  return template.innerHTML
}

watch(() => [props.layout, props.tab.source, props.tab.projectId,props.tab.stages.join(',')], () => {
  clearTimeout(delay)
  request?.abort()
  if (props.layout === 'source') return
  const current = new AbortController()
  request = current
  delay = setTimeout(async () => {
    try {
      const result = await api<{ html: string }>(wsURL(props.tab.id) + '/preview', { method: 'POST',
        body: JSON.stringify({ relativePath: props.tab.path, projectId:props.tab.projectId,markdown: props.tab.source }), signal: current.signal })
      if (current.signal.aborted) return
      previewError.value = ''
      previewHTML.value = stagedPreview(result.html)
      await nextTick()
      if (article.value && !current.signal.aborted) await decorateReader(article.value)
      if (preview.value && !current.signal.aborted) preview.value.scrollTop = props.tab.previewScroll
    } catch (error) { if (!current.signal.aborted) previewError.value = report(error) }
  }, 180)
}, { immediate: true })

watch(sourceVisible, async visible => { if (visible) { await nextTick(); focusSource(false) } }, { immediate: true })
onBeforeUnmount(() => { clearTimeout(delay); request?.abort() })

function paste(event: ClipboardEvent) {
  const files = Array.from(event.clipboardData?.files ?? [])
  if (!files.length) return
  event.preventDefault()
  remember()
  emit('files', files)
}

function drop(event: DragEvent) {
  const files = Array.from(event.dataTransfer?.files ?? [])
  if (!files.length) return
  event.preventDefault()
  remember()
  emit('files', files)
}

function follow(event: MouseEvent) {
  const link = (event.target as Element).closest<HTMLAnchorElement>('a[data-heading-link]')
  if (link && link.hash) {
    event.preventDefault()
    const id = decodeURIComponent(link.hash.slice(1))
    article.value?.querySelector<HTMLElement>('#' + CSS.escape(id))?.scrollIntoView({ block: 'start' })
  } else emit('link', event)
}

defineExpose({ focusSource })
</script>

<template>
  <div class="editor-panes" :data-layout="layout">
    <textarea v-show="sourceVisible" ref="textarea" class="editor-source" aria-label="Markdown source" spellcheck="false"
      :value="tab.source" @input="updateSource(tab, ($event.target as HTMLTextAreaElement).value); remember()"
      @select="remember" @scroll="remember" @click="remember" @keyup="remember" @blur="remember"
      @paste="paste" @dragover.prevent @drop="drop" />
    <section v-if="layout !== 'source'" ref="preview" class="editor-preview" aria-label="Markdown preview" tabindex="0"
      @scroll="tab.previewScroll = ($event.currentTarget as HTMLElement).scrollTop">
      <p v-if="previewError" class="notice" role="status">{{ previewError }}</p>
      <article ref="article" class="markdown" @click="follow" @error.capture="emit('imageError', $event)" v-html="previewHTML"></article>
    </section>
  </div>
</template>
