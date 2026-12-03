<script setup lang="ts">
import { onMounted, ref } from 'vue'

defineProps<{ title: string }>()
const emit = defineEmits<{ cancel: [] }>()
const dialog = ref<HTMLDialogElement>()
onMounted(() => dialog.value?.showModal())
</script>

<template>
  <dialog ref="dialog" class="workbench-dialog" aria-labelledby="workbench-dialog-title"
    @keydown.esc.capture.stop.prevent="emit('cancel')" @cancel.prevent="emit('cancel')">
    <header class="section-heading">
      <h2 id="workbench-dialog-title">{{ title }}</h2>
      <button type="button" aria-label="Close dialog" @click="emit('cancel')">×</button>
    </header>
    <slot />
  </dialog>
</template>
