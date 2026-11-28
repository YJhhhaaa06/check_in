<script setup lang="ts">
import type { BudgetInfo } from '../api'
import { yuan } from '../lib/money'

defineProps<{ budget: BudgetInfo | null }>()
const emit = defineEmits<{ edit: [] }>()
</script>

<template>
  <div class="rounded-xl bg-white px-4 py-4">
    <div class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <p class="text-sm font-medium text-zinc-700">月度总预算</p>
        <template v-if="budget && budget.monthlyBudget > 0">
          <p class="mt-1 text-xs text-zinc-500">
            已分配 ¥{{ yuan(budget.allocated) }} / 总预算 ¥{{ yuan(budget.monthlyBudget) }}
          </p>
          <p
            class="mt-1 text-xs"
            :class="budget.remaining > 0 ? 'text-zinc-400' : 'text-amber-600'"
          >
            剩余 ¥{{ yuan(budget.remaining) }}
          </p>
        </template>
        <p v-else class="mt-1 text-xs leading-relaxed text-zinc-500">
          设置一个月度总预算，再分配给不同目标。所有合约的预算之和不能超过它。
        </p>
      </div>
      <button
        type="button"
        class="shrink-0 rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-600"
        @click="emit('edit')"
      >
        {{ budget && budget.monthlyBudget > 0 ? '调整' : '设置' }}
      </button>
    </div>
  </div>
</template>
