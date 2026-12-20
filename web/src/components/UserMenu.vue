<script setup lang="ts">
import type { BudgetInfo, Me } from '../api'
import BudgetCard from './BudgetCard.vue'
import SheetModal from './SheetModal.vue'

defineProps<{ me: Me; budget: BudgetInfo | null; demo?: boolean }>()
const emit = defineEmits<{
  close: []
  editBudget: []
  nickname: []
  password: []
  logout: []
  reset: []
}>()
</script>

<template>
  <SheetModal @close="emit('close')">
    <div class="p-5">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <p class="truncate text-base font-semibold">{{ me.name || me.account }}</p>
          <p class="truncate text-xs text-zinc-400">{{ me.account }}</p>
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

      <div class="mt-4">
        <BudgetCard :budget="budget" @edit="emit('editBudget')" />
      </div>

      <div class="mt-4 divide-y divide-zinc-100 overflow-hidden rounded-2xl bg-white">
        <button
          type="button"
          class="flex w-full items-center justify-between px-4 py-3 text-left text-sm text-zinc-700"
          @click="emit('nickname')"
        >
          修改昵称
          <span class="text-zinc-300">›</span>
        </button>
        <button
          type="button"
          class="flex w-full items-center justify-between px-4 py-3 text-left text-sm text-zinc-700"
          @click="emit('password')"
        >
          修改密码
          <span class="text-zinc-300">›</span>
        </button>
        <button
          v-if="demo"
          type="button"
          class="flex w-full items-center justify-between px-4 py-3 text-left text-sm text-amber-700"
          @click="emit('reset')"
        >
          重置演示数据
          <span class="text-zinc-300">›</span>
        </button>
        <button
          type="button"
          class="flex w-full items-center justify-between px-4 py-3 text-left text-sm text-red-600"
          @click="emit('logout')"
        >
          退出登录
        </button>
      </div>
    </div>
  </SheetModal>
</template>
