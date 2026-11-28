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
        <p class="text-sm font-medium text-zinc-700">每月可花</p>
        <template v-if="budget && budget.monthlyBudget > 0">
          <p class="mt-1 text-xs text-zinc-500">
            ¥{{ yuan(budget.monthlyBudget) }} / 月 · 折合每天 ¥{{ yuan(budget.dailyLimit) }}
          </p>
          <p
            class="mt-1 text-xs"
            :class="budget.remaining > 0 ? 'text-zinc-400' : 'text-amber-600'"
          >
            {{ budget.month }}已占用 ¥{{ yuan(budget.usedThisMonth) }}，剩余
            ¥{{ yuan(budget.remaining) }}
          </p>
        </template>
        <p v-else class="mt-1 text-xs leading-relaxed text-zinc-500">
          先设一个月度上限。合约在每个自然月发出的额度，加起来不会超过它。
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
