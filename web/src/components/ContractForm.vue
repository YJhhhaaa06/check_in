<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Contract } from '../api'

const emit = defineEmits<{ created: [Contract] }>()

const title = ref('')
const budget = ref<number | string>(3000)
const days = ref<number | string>(30)
const startDate = ref(new Date().toISOString().slice(0, 10))
const error = ref('')
const submitting = ref(false)

const preview = computed(() => {
  const b = Number(budget.value)
  const n = Number(days.value)
  if (!b || !n || b <= 0 || n <= 0) return null
  const initial = Math.round((b / n) * 7 * 100) / 100
  const daily = Math.round(((b - initial) / n) * 100) / 100
  return { initial, daily }
})

async function submit() {
  if (submitting.value) return
  error.value = ''
  submitting.value = true
  try {
    const c = await api.createContract({
      title: title.value.trim(),
      monthlyBudget: Number(budget.value),
      periodDays: Number(days.value),
      startDate: startDate.value,
    })
    emit('created', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <form class="space-y-6" @submit.prevent="submit">
    <div>
      <label class="mb-2 block text-sm font-medium text-zinc-700">你要做到什么</label>
      <input
        v-model="title"
        type="text"
        maxlength="128"
        placeholder="例如：戒外卖 / 每天背 10 个单词"
        class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
      />
    </div>

    <div class="grid grid-cols-2 gap-4">
      <div>
        <label class="mb-2 block text-sm font-medium text-zinc-700">月度预算</label>
        <input
          v-model="budget"
          type="number"
          min="1"
          step="0.01"
          class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
      </div>
      <div>
        <label class="mb-2 block text-sm font-medium text-zinc-700">周期天数</label>
        <input
          v-model="days"
          type="number"
          min="1"
          max="366"
          class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
      </div>
    </div>

    <div>
      <label class="mb-2 block text-sm font-medium text-zinc-700">起始日</label>
      <input
        v-model="startDate"
        type="date"
        class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
      />
    </div>

    <div v-if="preview" class="rounded-xl bg-zinc-100 px-4 py-3 text-sm text-zinc-600">
      <div class="flex items-center justify-between">
        <span>开局可用</span>
        <span class="font-medium text-zinc-900">¥{{ preview.initial }}</span>
      </div>
      <div class="mt-1 flex items-center justify-between">
        <span>每完成一天解锁</span>
        <span class="font-medium text-zinc-900">¥{{ preview.daily }}</span>
      </div>
    </div>

    <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

    <button
      type="submit"
      :disabled="submitting || !title.trim()"
      class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
    >
      {{ submitting ? '创建中…' : '开始这个合约' }}
    </button>
  </form>
</template>
