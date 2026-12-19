<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type SupervisedItem } from '../api'
import { stateLabel, stateTone } from '../lib/state'

const emit = defineEmits<{ open: [number] }>()

const items = ref<SupervisedItem[]>([])
const loading = ref(true)
const error = ref('')

onMounted(async () => {
  try {
    items.value = await api.listSupervised()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <section class="space-y-5">
    <div>
      <h2 class="text-base font-semibold tracking-tight">我监督的</h2>
      <p class="mt-1 text-xs text-zinc-500">好友分享与互相监督的合约。</p>
    </div>

    <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
    <p v-else-if="error" class="text-sm text-red-600">{{ error }}</p>
    <p
      v-else-if="!items.length"
      class="rounded-xl bg-white px-4 py-6 text-center text-sm text-zinc-400"
    >
      还没有监督中的合约。
    </p>
    <div v-else class="space-y-3">
      <button
        v-for="item in items"
        :key="item.id"
        type="button"
        class="w-full rounded-xl bg-white px-4 py-4 text-left transition hover:ring-1 hover:ring-zinc-300"
        @click="emit('open', item.id)"
      >
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <p class="truncate text-sm font-medium">{{ item.title }}</p>
            <p class="mt-1 truncate text-xs text-zinc-400">
              由 {{ item.ownerName || item.ownerAccount }} 分享
            </p>
          </div>
          <span
            class="shrink-0 rounded-full bg-zinc-100 px-2 py-0.5 text-xs"
            :class="stateTone(item.submissionState)"
          >
            {{ stateLabel(item.submissionState) }}
          </span>
        </div>
        <div v-if="item.mutual" class="mt-2 flex flex-wrap items-center gap-1.5 text-[11px]">
          <span class="rounded-full bg-zinc-900 px-2 py-0.5 font-medium text-white">
            互相监督
          </span>
          <span
            v-if="item.pendingApprovals"
            class="rounded-full bg-amber-100 px-2 py-0.5 font-medium text-amber-700"
          >
            {{ item.pendingApprovals }} 项待审批
          </span>
        </div>
        <p class="mt-2 text-xs text-zinc-400">
          {{ item.startDate }} 起，共 {{ item.periodDays }} 天
          <span v-if="item.submissionState !== 'active' && item.submissionState !== 'failed'">
            · 截止 {{ item.deadline }}
          </span>
        </p>
      </button>
    </div>
  </section>
</template>
