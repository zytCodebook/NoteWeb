<script setup lang="ts">
export interface TreeEntry {
  name: string
  relativePath: string
  kind: 'directory' | 'markdown'
}

defineProps<{
  directory: string
  children: Record<string, TreeEntry[]>
  expanded: Set<string>
  selected: string
}>()

const emit = defineEmits<{
  toggle: [path: string]
  open: [path: string]
}>()
</script>

<template>
  <ul v-if="children[directory]?.length" class="workspace-tree">
    <li v-for="entry in children[directory]" :key="entry.relativePath">
      <button
        v-if="entry.kind === 'directory'"
        class="tree-entry"
        type="button"
        :aria-expanded="expanded.has(entry.relativePath)"
        @click="emit('toggle', entry.relativePath)"
      >
        <span class="tree-icon" aria-hidden="true">{{ expanded.has(entry.relativePath) ? '▾' : '▸' }}</span>
        {{ entry.name }}
      </button>
      <button
        v-else
        class="tree-entry"
        type="button"
        :aria-current="selected === entry.relativePath ? 'page' : undefined"
        @click="emit('open', entry.relativePath)"
      >
        <span class="tree-icon" aria-hidden="true">·</span>{{ entry.name }}
      </button>
      <WorkspaceTree
        v-if="entry.kind === 'directory' && expanded.has(entry.relativePath)"
        :directory="entry.relativePath"
        :children="children"
        :expanded="expanded"
        :selected="selected"
        @toggle="emit('toggle', $event)"
        @open="emit('open', $event)"
      />
    </li>
  </ul>
</template>
