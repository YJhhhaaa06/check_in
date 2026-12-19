<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, type Contract, type Goal } from '../api'
import { yuan } from '../lib/money'
import { lockScroll, unlockScroll } from '../lib/scroll'

const props = defineProps<{ contract: Contract }>()
const emit = defineEmits<{ close: []; updated: [Contract] }>()

const title = ref(props.contract.title)
const error = ref('')
const busy = ref(false)
const editingKey = ref<string | null>(null)
const editName = ref('')
const editQuota = ref<number | string>('')
const newName = ref('')
const newQuota = ref<number | string>('')
const titleInput = ref<HTMLInputElement | null>(null)

const cents = (v: number | string) => Math.round(Number(v) * 100) || 0
const titleChanged = computed(() => title.value.trim() !== props.contract.title)
const canAdd = computed(
  () => !!newName.value.trim() && cents(newQuota.value) > 0 && props.contract.goals.length < 12,
)
const todayTotal = computed(() =>
  props.contract.goals.filter((g) => g.activeToday).reduce((s, g) => s + g.dailyQuota, 0),
)

// 编辑时以「明天起生效」的额度为起点，否则用户会看到改完又跳回旧值
function effectiveQuota(g: Goal) {
  return g.pendingFrom && g.pendingQuota ? g.pendingQuota : g.dailyQuota
}

function quotaLabel(g: Goal) {
  if (!g.activeToday) return `¥${yuan(g.pendingQuota ?? 0)} / 天 · 明天起生效`
  if (g.pendingFrom) return `每天 ¥${yuan(g.dailyQuota)} · 明天起 ¥${yuan(g.pendingQuota ?? 0)}`
  if (g.endsToday) return `每天 ¥${yuan(g.dailyQuota)} · 明天起不再要求`
  return `每天 ¥${yuan(g.dailyQuota)}`
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}

onMounted(() => {
  lockScroll()
  window.addEventListener('keydown', onKey)
  titleInput.value?.focus()
})

onBeforeUnmount(() => {
  unlockScroll()
  window.removeEventListener('keydown', onKey)
})

async function run(fn: () => Promise<Contract>) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    emit('updated', await fn())
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

async function saveTitle() {
  if (!title.value.trim() || !titleChanged.value) return
  await run(() => api.updateContract(props.contract.id, { title: title.value.trim() }))
}

function startEdit(g: Goal) {
  editingKey.value = g.key
  editName.value = g.name
  editQuota.value = Number((effectiveQuota(g) / 100).toFixed(2))
}

async function saveGoal(g: Goal) {
  if (!editName.value.trim() || cents(editQuota.value) <= 0) {
    error.value = '目标名和每日额度都要填'
    return
  }
  await run(() =>
    api.updateGoal(props.contract.id, g.key, {
      name: editName.value.trim(),
      dailyQuota: cents(editQuota.value),
    }),
  )
  editingKey.value = null
}

async function removeGoal(g: Goal) {
  if (!window.confirm(`删除目标「${g.name}」？今天仍然需要完成，明天起不再要求。`)) return
  await run(() => api.deleteGoal(props.contract.id, g.key))
  if (editingKey.value === g.key) editingKey.value = null
}

async function addGoal() {
  if (!canAdd.value) return
  await run(() =>
    api.addGoal(props.contract.id, {
      name: newName.value.trim(),
      dailyQuota: cents(newQuota.value),
    }),
  )
  newName.value = ''
  newQuota.value = ''
}
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-end justify-center bg-black/30 px-4 py-6 sm:items-center"
    @click.self="emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      class="max-h-full w-full max-w-sm overflow-y-auto rounded-2xl bg-white p-6 shadow-xl"
    >
      <div class="mb-5 flex items-start justify-between gap-4">
        <div>
          <h2 class="text-lg font-semibold tracking-tight">编辑规则</h2>
          <p class="mt-1 text-xs text-zinc-400">周期、起始日与初始额度不可修改</p>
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

      <div class="space-y-5">
        <div>
          <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="edit-title">
            合约名
          </label>
          <div class="flex gap-2">
            <input
              id="edit-title"
              ref="titleInput"
              v-model="title"
              type="text"
              maxlength="128"
              class="min-w-0 flex-1 rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
            <button
              type="button"
              class="shrink-0 rounded-xl border border-zinc-300 px-4 text-sm font-medium text-zinc-700 disabled:opacity-30"
              :disabled="busy || !title.trim() || !titleChanged"
              @click="saveTitle"
            >
              保存
            </button>
          </div>
        </div>

        <div>
          <div class="mb-2 flex items-baseline justify-between">
            <span class="text-sm font-medium text-zinc-700">目标</span>
            <span class="text-xs text-zinc-400">每天合计 ¥{{ yuan(todayTotal) }}</span>
          </div>

          <div class="space-y-2">
            <div v-for="g in contract.goals" :key="g.key" class="rounded-xl border border-zinc-200 px-3 py-3">
              <template v-if="editingKey === g.key">
                <input
                  v-model="editName"
                  type="text"
                  maxlength="64"
                  class="w-full rounded-lg border border-zinc-200 px-3 py-2 text-sm outline-none focus:border-zinc-900"
                />
                <div class="mt-2 flex items-center gap-2">
                  <div class="relative min-w-0 flex-1">
                    <input
                      v-model="editQuota"
                      type="number"
                      min="0.01"
                      step="0.01"
                      class="w-full rounded-lg border border-zinc-200 px-3 py-2 pr-10 text-sm outline-none focus:border-zinc-900"
                    />
                    <span class="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs text-zinc-400">
                      /天
                    </span>
                  </div>
                  <button
                    type="button"
                    class="shrink-0 rounded-lg bg-zinc-900 px-3 py-2 text-xs font-medium text-white disabled:opacity-30"
                    :disabled="busy"
                    @click="saveGoal(g)"
                  >
                    保存
                  </button>
                  <button
                    type="button"
                    class="shrink-0 text-xs text-zinc-400"
                    @click="editingKey = null"
                  >
                    取消
                  </button>
                </div>
              </template>
              <template v-else>
                <div class="flex items-center justify-between gap-3">
                  <div class="min-w-0">
                    <p class="truncate text-sm text-zinc-800">{{ g.name }}</p>
                    <p
                      class="mt-0.5 text-xs"
                      :class="g.endsToday ? 'text-amber-600' : 'text-zinc-400'"
                    >
                      {{ quotaLabel(g) }}
                    </p>
                  </div>
                  <div v-if="!g.endsToday" class="flex shrink-0 items-center gap-2">
                    <button
                      type="button"
                      class="text-xs text-zinc-500 underline underline-offset-2"
                      @click="startEdit(g)"
                    >
                      改
                    </button>
                    <button
                      type="button"
                      class="text-xs text-zinc-400 hover:text-red-600"
                      :disabled="contract.goals.length <= 1"
                      @click="removeGoal(g)"
                    >
                      删除
                    </button>
                  </div>
                </div>
              </template>
            </div>
          </div>

          <div v-if="contract.goals.length < 12" class="mt-3 rounded-xl bg-zinc-50 px-3 py-3">
            <p class="mb-2 text-xs text-zinc-500">新增目标</p>
            <div class="flex items-center gap-2">
              <input
                v-model="newName"
                type="text"
                maxlength="64"
                placeholder="目标名"
                class="min-w-0 flex-1 rounded-lg border border-zinc-200 bg-white px-3 py-2 text-sm outline-none focus:border-zinc-900"
              />
              <div class="relative w-24 shrink-0">
                <input
                  v-model="newQuota"
                  type="number"
                  min="0.01"
                  step="0.01"
                  placeholder="0"
                  class="w-full rounded-lg border border-zinc-200 bg-white px-3 py-2 pr-9 text-sm outline-none focus:border-zinc-900"
                />
                <span class="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs text-zinc-400">
                  /天
                </span>
              </div>
              <button
                type="button"
                class="shrink-0 rounded-lg bg-zinc-900 px-3 py-2 text-xs font-medium text-white disabled:opacity-30"
                :disabled="busy || !canAdd"
                @click="addGoal"
              >
                添加
              </button>
            </div>
          </div>
        </div>

        <p class="rounded-lg bg-zinc-50 px-3 py-2 text-xs leading-relaxed text-zinc-500">
          增删目标与改额度都从明天起生效，今天仍按原规则结算。
          <span v-if="contract.strict">严格模式下，这些改动会通知监督者。</span>
        </p>
        <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
      </div>
    </div>
  </div>
</template>
