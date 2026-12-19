<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, type BudgetInfo } from '../api'
import { yuan } from '../lib/money'
import { lockScroll, unlockScroll } from '../lib/scroll'

const props = defineProps<{ budget: BudgetInfo | null }>()
const emit = defineEmits<{ close: []; saved: [BudgetInfo] }>()

const amount = ref<number | string>(
  props.budget && props.budget.monthlyBudget > 0
    ? Number((props.budget.monthlyBudget / 100).toFixed(2))
    : '',
)
const error = ref('')
const submitting = ref(false)
const input = ref<HTMLInputElement | null>(null)

const dailyHint = computed(() => Math.floor((Math.round(Number(amount.value) * 100) || 0) / 30))

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}

onMounted(() => {
  lockScroll()
  window.addEventListener('keydown', onKey)
  input.value?.focus()
})

onBeforeUnmount(() => {
  unlockScroll()
  window.removeEventListener('keydown', onKey)
})

async function submit() {
  if (submitting.value) return
  const cents = Math.round(Number(amount.value) * 100)
  if (!cents || cents <= 0) {
    error.value = '请输入大于 0 的额度'
    return
  }
  if (props.budget && cents < props.budget.usedThisMonth) {
    error.value = `${props.budget.month}已占用 ¥${yuan(props.budget.usedThisMonth)}，不能低于它`
    return
  }
  error.value = ''
  submitting.value = true
  try {
    const b = await api.setBudget(cents)
    emit('saved', b)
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
    <div role="dialog" aria-modal="true" class="w-full max-w-sm rounded-2xl bg-white p-6 shadow-xl">
      <div class="mb-5 flex items-start justify-between gap-4">
        <div>
          <h2 class="text-lg font-semibold tracking-tight">每月可花</h2>
          <p class="mt-1 text-xs text-zinc-400">合约在每个自然月发出的额度不能超过它</p>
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
          <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="budget-total">
            每月可花（元）
          </label>
          <input
            id="budget-total"
            ref="input"
            v-model="amount"
            type="number"
            min="0.01"
            step="0.01"
            class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
          />
          <p v-if="dailyHint > 0" class="mt-1.5 text-xs text-zinc-400">
            折合每天 ¥{{ yuan(dailyHint) }}
          </p>
        </div>

        <p
          v-if="budget && budget.usedThisMonth > 0"
          class="rounded-lg bg-zinc-50 px-3 py-2 text-xs leading-relaxed text-zinc-500"
        >
          {{ budget.month }}已经承诺了 ¥{{ yuan(budget.usedThisMonth) }}，额度不能低于这个数。
        </p>
        <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

        <button
          type="submit"
          :disabled="submitting"
          class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
        >
          {{ submitting ? '保存中…' : '保存' }}
        </button>
      </form>
    </div>
  </div>
</template>
