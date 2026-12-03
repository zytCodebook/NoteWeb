import { ref, watch } from 'vue'

export const themeChoices = ['light', 'dark', 'system'] as const
type Theme = typeof themeChoices[number]
let saved: string | null = null
try { saved = localStorage.getItem('devknowledge.appearance') } catch { /* preference storage unavailable */ }
export const theme = ref<Theme>(themeChoices.find(choice => choice === saved) ?? 'system')
watch(theme, value => {
  document.documentElement.dataset.appearance = value
  try { localStorage.setItem('devknowledge.appearance', value) } catch { /* preference storage unavailable */ }
}, { immediate: true })
