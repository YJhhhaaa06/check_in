<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, type BudgetInfo, type Contract } from '../api'
import { yuan } from '../lib/money'

const props = defineProps<{ contract: Contract; budgetInfo: BudgetInfo | null }>()
const emit = defineEmits<{ close: []; updated: [Contract] }>()

const title = ref(props.contract.title)
const budget = ref<number | string>(Number((props.contract.monthlyBudget / 100).toFixed(2)))
const error = ref('')
const submitting = ref(false)
const titleInput = ref<HTMLInputElement | null>(null)

const available = computed(
  () => (props.budgetInfo?.remaining ?? 0) + props.contract.monthlyBudget,
)
const overBudget = computed(() => Math.round(Number(budget.value) * 100) > available.value)

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}

onMounted(() => {
  document.body.style.overflow = 'hidden'
  window.addEventListener('keydown', onKey)
  titleInput.value?.focus()
})

onBeforeUnmount(() => {
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onKey)
})

async function submit() {
  if (submitting.value) return
  error.value = ''
  if (overBudget.value) {
    error.value = '超出可用预算'
    return
  }
  submitting.value = true
  try {
    const c = await api.updateContract(props.contract.id, {
      title: title.value.trim(),
      monthlyBudget: Math.round(Number(budget.value) * 100),
    })
    emit('updated', c)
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
          <h2 class="text-lg font-semibold tracking-tight">编辑规则</h2>
          <p class="mt-1 text-xs text-zinc-400">周期与起始日不可修改</p>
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
          <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="edit-title">
            目标名
          </label>
          <input
            id="edit-title"
            ref="titleInput"
            v-model="title"
            type="text"
            maxlength="128"
            class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
          />
        </div>
        <div>
          <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="edit-budget">
            月度预算（元）
          </label>
          <input
            id="edit-budget"
            v-model="budget"
            type="number"
            min="0.01"
            step="0.01"
            class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
          />
        </div>

        <p v-if="budgetInfo" class="text-xs text-zinc-400">
          最多可分配到 ¥{{ yuan(available) }}（含当前合约的预算）
        </p>
        <p v-if="overBudget" class="text-sm text-red-600">超出可用预算</p>

        <p class="rounded-lg bg-zinc-50 px-3 py-2 text-xs leading-relaxed text-zinc-500">
          修改预算会按新预算重算额度，历史打卡记录保留。
          <span v-if="contract.strict">严格模式下，本次修改会通知监督者。</span>
        </p>
        <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

        <button
          type="submit"
          :disabled="submitting || !title.trim() || overBudget"
          class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
        >
          {{ submitting ? '保存中…' : '保存' }}
        </button>
      </form>
    </div>
  </div>
</template>
