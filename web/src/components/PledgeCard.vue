<script setup lang="ts">
import { ref, watch } from 'vue'
import { api, type Contract, type Pledge } from '../api'

const props = defineProps<{
  contractId: number
  pledge?: Pledge
  editable?: boolean
  token?: string
}>()
const emit = defineEmits<{ saved: [Contract] }>()

const editing = ref(false)
const confirming = ref(false)
const saving = ref(false)
const error = ref('')
const text = ref('')
const file = ref<File | null>(null)
const removeImage = ref(false)

watch(editing, (on) => {
  if (on) {
    text.value = props.pledge?.text ?? ''
    file.value = null
    removeImage.value = false
    confirming.value = false
    error.value = ''
  }
})

function imageSrc(version?: number) {
  if (props.token) {
    const q = version ? `?version=${version}` : ''
    return `/api/share/${props.token}/pledge/image${q}`
  }
  return api.pledgeImageUrl(props.contractId, version)
}

function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  file.value = input.files?.[0] ?? null
  if (file.value) removeImage.value = false
}

function submit() {
  // 修改已有资料会通知监督者，先让用户确认这一步
  if (props.pledge) {
    confirming.value = true
    return
  }
  void save()
}

async function save() {
  saving.value = true
  error.value = ''
  try {
    const c = await api.savePledge(props.contractId, {
      text: text.value,
      image: file.value,
      removeImage: removeImage.value,
    })
    emit('saved', c)
    editing.value = false
    confirming.value = false
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="rounded-xl bg-white px-4 py-3">
    <div class="flex items-center justify-between gap-3">
      <p class="text-xs font-medium text-zinc-500">承诺资料</p>
      <button
        v-if="editable && !editing"
        type="button"
        class="text-xs text-zinc-500 underline underline-offset-2 hover:text-zinc-900"
        @click="editing = true"
      >
        {{ pledge ? '编辑' : '填写' }}
      </button>
    </div>

    <template v-if="!editing">
      <p v-if="!pledge" class="mt-2 text-xs leading-relaxed text-zinc-400">
        还没有承诺资料。写一句当初为什么立这个约，监督者能看到。
      </p>
      <template v-else>
        <p v-if="pledge.text" class="mt-2 whitespace-pre-line text-sm leading-relaxed text-zinc-700">
          {{ pledge.text }}
        </p>
        <img
          v-if="pledge.hasImage"
          :src="imageSrc()"
          alt="承诺资料图片"
          class="mt-2 max-h-64 w-full rounded-lg object-cover"
        />
        <p class="mt-2 text-xs text-zinc-400">第 {{ pledge.version }} 版 · {{ pledge.updatedAt }}</p>
      </template>
    </template>

    <form v-else class="mt-2 space-y-2" @submit.prevent="submit">
      <textarea
        v-model="text"
        rows="3"
        maxlength="500"
        placeholder="当初为什么立这个约？"
        class="w-full rounded-lg border border-zinc-200 px-3 py-2 text-sm text-zinc-800 outline-none focus:border-zinc-400"
      />
      <div class="flex items-center gap-3 text-xs text-zinc-500">
        <input
          type="file"
          accept="image/jpeg,image/png,image/webp"
          class="block w-full text-xs text-zinc-500 file:mr-2 file:rounded-full file:border-0 file:bg-zinc-100 file:px-3 file:py-1 file:text-xs file:text-zinc-600"
          @change="onFile"
        />
      </div>
      <label v-if="pledge?.hasImage && !file" class="flex items-center gap-2 text-xs text-zinc-500">
        <input v-model="removeImage" type="checkbox" class="h-3 w-3" />
        移除当前图片
      </label>

      <p v-if="confirming" class="rounded-lg bg-red-50 px-3 py-2 text-xs leading-relaxed text-red-600">
        修改会通知监督者，并永久保留修改前的版本。确定要改吗？
      </p>
      <p v-else-if="pledge" class="text-xs leading-relaxed text-amber-600">
        修改会通知监督者，并保留旧版本。
      </p>
      <p v-if="error" class="text-xs text-red-600">{{ error }}</p>

      <div class="flex items-center justify-end gap-3">
        <button
          type="button"
          class="text-xs text-zinc-500"
          :disabled="saving"
          @click="editing = false"
        >
          取消
        </button>
        <button
          v-if="confirming"
          type="button"
          class="rounded-full bg-red-600 px-3 py-1 text-xs font-medium text-white disabled:opacity-50"
          :disabled="saving"
          @click="save"
        >
          确认修改
        </button>
        <button
          v-else
          type="submit"
          class="rounded-full bg-zinc-900 px-3 py-1 text-xs font-medium text-white disabled:opacity-50"
          :disabled="saving"
        >
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </div>
    </form>
  </div>
</template>
