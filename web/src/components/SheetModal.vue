<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { lockScroll, unlockScroll } from '../lib/scroll'

const emit = defineEmits<{ close: [] }>()

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}

onMounted(() => {
  lockScroll()
  window.addEventListener('keydown', onKey)
})

onBeforeUnmount(() => {
  unlockScroll()
  window.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div
    class="fixed inset-0 z-40 flex items-end justify-center bg-black/30 sm:items-center sm:p-4"
    @click.self="emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      class="max-h-[88vh] w-full max-w-md overflow-y-auto rounded-t-3xl bg-zinc-50 shadow-xl sm:rounded-3xl"
    >
      <slot />
    </div>
  </div>
</template>
