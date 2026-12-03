import { onMounted, onUnmounted, shallowRef, ref } from 'vue'

interface Heading {
  id: string
  label: string
  level: number
  element: HTMLElement
}

const headingOffset = 28

export function useReaderOutline() {
  const headings = shallowRef<Heading[]>([])
  const currentHeading = ref('')
  let frame = 0

  function refresh() {
    let active = headings.value[0]?.id ?? ''
    for (const heading of headings.value) {
      if (heading.element.getBoundingClientRect().top > headingOffset + 1) break
      active = heading.id
    }
    const bottom = document.documentElement.scrollHeight - window.innerHeight
    if (bottom > 0 && window.scrollY >= bottom - 2) active = headings.value.at(-1)?.id ?? ''
    currentHeading.value = active
  }

  function schedule() {
    if (frame) return
    frame = requestAnimationFrame(() => {
      frame = 0
      refresh()
    })
  }

  function setArticle(article?: HTMLElement) {
    headings.value = Array.from(article?.querySelectorAll<HTMLElement>('h1[id], h2[id], h3[id], h4[id], h5[id], h6[id]') ?? [])
      .map(element => ({ element, id: element.id, label: element.textContent?.trim() ?? '', level: Number(element.tagName[1]) }))
      .filter(heading => heading.id && heading.label)
    refresh()
  }

  function scrollTo(id: string, withinHeading = 0) {
    const heading = headings.value.find(candidate => candidate.id === id)
    if (!heading) return false
    const top = window.scrollY + heading.element.getBoundingClientRect().top - headingOffset + withinHeading
    window.scrollTo({ top })
    refresh()
    return true
  }

  function position() {
    const heading = headings.value.find(candidate => candidate.id === currentHeading.value)
    return {
      headingId: heading?.id ?? '',
      scrollOffset: Math.round(window.scrollY),
      headingOffset: heading ? Math.round(headingOffset - heading.element.getBoundingClientRect().top) : 0,
    }
  }

  onMounted(() => {
    window.addEventListener('scroll', schedule, { passive: true })
    window.addEventListener('resize', schedule)
  })
  onUnmounted(() => {
    window.removeEventListener('scroll', schedule)
    window.removeEventListener('resize', schedule)
    cancelAnimationFrame(frame)
  })

  return { headings, currentHeading, setArticle, scrollTo, position, refresh }
}
