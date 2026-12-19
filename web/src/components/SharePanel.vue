<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { api, type ContractShare, type Supervisor } from '../api'

const props = defineProps<{
  contractId: number
  editable?: boolean
  supervisors?: Supervisor[]
}>()
const emit = defineEmits<{ openFriends: [] }>()

const rows = ref<ContractShare[]>([])
const loading = ref(true)
const error = ref('')
const busyId = ref<number | null>(null)
let loadSeq = 0

async function load() {
  const seq = ++loadSeq
  const contractId = props.contractId
  error.value = ''
  if (!props.editable) {
    rows.value = []
    loading.value = false
    return
  }
  loading.value = true
  rows.value = []
  try {
    const data = await api.listContractShares(contractId)
    if (seq !== loadSeq || props.contractId !== contractId) return
    rows.value = data
  } catch (e) {
    if (seq !== loadSeq || props.contractId !== contractId) return
    rows.value = []
    error.value = (e as Error).message
  } finally {
    if (seq === loadSeq && props.contractId === contractId) loading.value = false
  }
}

async function toggle(row: ContractShare) {
  if (busyId.value !== null) return
  const contractId = props.contractId
  busyId.value = row.id
  error.value = ''
  try {
    if (row.shared) {
      await api.unshareContract(contractId, row.id)
    } else {
      await api.shareContract(contractId, row.id)
    }
    if (props.contractId !== contractId) return
    row.shared = !row.shared
  } catch (e) {
    if (props.contractId === contractId) error.value = (e as Error).message
  } finally {
    busyId.value = null
  }
}

onMounted(load)
watch(
  () => `${props.contractId}:${props.editable}`,
  () => {
    busyId.value = null
    void load()
  },
)
</script>

<template>
  <section class="space-y-3">
    <div>
      <h2 class="text-sm font-medium text-zinc-700">监督者</h2>
      <p class="mt-1 text-xs leading-relaxed text-zinc-400">
        <template v-if="editable">
          被分享的好友可以查看打卡、额度与对账结果，看不到消费明细。可随时撤销。
        </template>
        <template v-else>合约已结束，监督者名单只读展示。</template>
      </p>
    </div>

    <template v-if="editable">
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
            <p class="flex min-w-0 items-center gap-1.5 text-sm">
              <span class="truncate">{{ row.name || row.account }}</span>
              <span
                v-if="row.mutual"
                class="shrink-0 rounded-full bg-zinc-900 px-1.5 py-0.5 text-[10px] font-medium text-white"
              >
                互相监督
              </span>
            </p>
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
    </template>

    <template v-else>
      <p
        v-if="!supervisors?.length"
        class="rounded-xl bg-white px-4 py-4 text-xs text-zinc-400"
      >
        还没有监督者。
      </p>
      <div v-else class="space-y-2">
        <div
          v-for="s in supervisors"
          :key="s.id"
          class="flex items-center justify-between gap-3 rounded-xl bg-white px-4 py-3"
        >
          <div class="min-w-0">
            <p class="truncate text-sm">{{ s.name || s.account }}</p>
            <p class="truncate text-xs text-zinc-400">{{ s.account }}</p>
          </div>
          <span class="shrink-0 rounded-full bg-zinc-100 px-2 py-0.5 text-xs text-zinc-500">
            监督者
          </span>
        </div>
      </div>
    </template>
  </section>
</template>
