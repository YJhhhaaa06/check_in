<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { api } from '../api'
import { lockScroll, unlockScroll } from '../lib/scroll'

const props = defineProps<{ currentName: string }>()
const emit = defineEmits<{ close: []; saved: [name: string] }>()

const name = ref(props.currentName)
const error = ref('')
const submitting = ref(false)
const inputRef = ref<HTMLInputElement | null>(null)

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}

onMounted(() => {
  lockScroll()
  window.addEventListener('keydown', onKey)
  inputRef.value?.focus()
  inputRef.value?.select()
})

onBeforeUnmount(() => {
  unlockScroll()
  window.removeEventListener('keydown', onKey)
})

async function submit() {
  if (submitting.value) return
  error.value = ''
  const next = name.value.trim()
  if (!next) {
    error.value = '昵称不能为空'
    return
  }
  submitting.value = true
  try {
    const me = await api.updateMeName(next)
    emit('saved', me.name)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/30 px-5 py-8"
    @click.self="emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="nickname-modal-title"
      class="w-full max-w-sm rounded-2xl bg-white p-6 shadow-xl"
    >
      <div class="mb-5 flex items-start justify-between gap-4">
        <div>
          <h2 id="nickname-modal-title" class="text-lg font-semibold tracking-tight">修改昵称</h2>
          <p class="mt-1 text-xs text-zinc-400">昵称会展示给你的好友与监督者</p>
        </div>
        <button
          type="button"
          class="text-xl leading-none text-zinc-400 hover:text-zinc-900"
          aria-label="关闭"
          @click="emit('close')"
        >
          ×
        </button>
      </div>

      <form class="space-y-4" @submit.prevent="submit">
        <div>
          <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="nickname-input">
            昵称
          </label>
          <input
            id="nickname-input"
            ref="inputRef"
            v-model="name"
            type="text"
            placeholder="最多 24 个字符"
            class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
          />
        </div>
        <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
        <button
          type="submit"
          :disabled="submitting || !name.trim()"
          class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
        >
          {{ submitting ? '保存中…' : '保存' }}
        </button>
      </form>
    </div>
  </div>
</template>
