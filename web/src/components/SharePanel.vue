<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type ContractShare } from '../api'

const props = defineProps<{ contractId: number }>()
const emit = defineEmits<{ openFriends: [] }>()

const rows = ref<ContractShare[]>([])
const loading = ref(true)
const error = ref('')
const busyId = ref<number | null>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    rows.value = await api.listContractShares(props.contractId)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

async function toggle(row: ContractShare) {
  if (busyId.value !== null) return
  busyId.value = row.id
  error.value = ''
  try {
    if (row.shared) {
      await api.unshareContract(props.contractId, row.id)
    } else {
      await api.shareContract(props.contractId, row.id)
    }
    row.shared = !row.shared
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busyId.value = null
  }
}

onMounted(load)
</script>

<template>
  <section class="space-y-3">
    <div>
      <h2 class="text-sm font-medium text-zinc-700">好友监督</h2>
      <p class="mt-1 text-xs leading-relaxed text-zinc-400">
        被分享的好友可以查看打卡、额度与对账结果，看不到消费明细。可随时撤销。
      </p>
    </div>

    <p v-if="loading" class="text-xs text-zinc-400">加载中…</p>
    <p v-else-if="error && !rows.length" class="text-sm text-red-600">{{ error }}</p>
    <p v-else-if="!rows.length" class="rounded-xl bg-white px-4 py-4 text-xs text-zinc-400">
      还没有好友。先去
      <button
        type="button"
        class="font-medium text-zinc-900 underline underline-offset-2"
        @click="emit('openFriends')"
      >
        好友页
      </button>
      添加，再回来分享。
    </p>
    <div v-else class="space-y-2">
      <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
      <div
        v-for="row in rows"
        :key="row.id"
        class="flex items-center justify-between gap-3 rounded-xl bg-white px-4 py-3"
      >
        <div class="min-w-0">
          <p class="truncate text-sm">{{ row.name || row.account }}</p>
          <p class="truncate text-xs text-zinc-400">{{ row.account }}</p>
        </div>
        <button
          type="button"
          class="shrink-0 rounded-lg px-3 py-1.5 text-xs font-medium transition disabled:opacity-30"
          :class="row.shared ? 'bg-zinc-900 text-white' : 'border border-zinc-200 text-zinc-600'"
          :disabled="busyId !== null"
          @click="toggle(row)"
        >
          {{ busyId === row.id ? '处理中…' : row.shared ? '已分享' : '分享' }}
        </button>
      </div>
    </div>
  </section>
</template>
