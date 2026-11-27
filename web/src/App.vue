<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Contract } from './api'
import ContractForm from './components/ContractForm.vue'
import ContractDetail from './components/ContractDetail.vue'
import SuperviseView from './components/SuperviseView.vue'

// 没有路由库：/s/{token} 是监督者的只读页，其余都进主流程
const shareMatch = window.location.pathname.match(/^\/s\/([^/]+)$/)
const shareToken = ref<string | null>(shareMatch ? shareMatch[1] : null)

const contracts = ref<Contract[]>([])
const current = ref<Contract | null>(null)
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    contracts.value = await api.listContracts()
    current.value = contracts.value[0] ?? null
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

function onCreated(c: Contract) {
  contracts.value = [c, ...contracts.value]
  current.value = c
}

function onUpdated(c: Contract) {
  current.value = c
  contracts.value = contracts.value.map((x) => (x.id === c.id ? c : x))
}

onMounted(() => {
  if (!shareToken.value) load()
})
</script>

<template>
  <SuperviseView v-if="shareToken" :token="shareToken" />
  <div v-else class="min-h-screen bg-zinc-50 text-zinc-900">
    <div class="mx-auto max-w-md px-5 pb-20 pt-10">
      <header class="mb-8">
        <h1 class="text-lg font-semibold tracking-tight">打卡</h1>
        <p class="mt-1 text-sm text-zinc-500">你的自律，是你消费的许可证</p>
      </header>

      <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
      <p v-else-if="error" class="text-sm text-red-600">{{ error }}</p>

      <template v-else>
        <ContractDetail v-if="current" :contract="current" @updated="onUpdated" />
        <ContractForm v-else @created="onCreated" />
      </template>
    </div>
  </div>
</template>
