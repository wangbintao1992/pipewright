<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
  modelValue: string[]
  suggestions?: string[]
  inputId?: string
  max?: number
  maxLength?: number
  disabled?: boolean
  placeholder?: string
  hasError?: boolean
}>(), {
  suggestions: () => [],
  max: 10,
  maxLength: 32,
  disabled: false,
  placeholder: '',
  hasError: false,
})

const emit = defineEmits<{
  (event: 'update:modelValue', value: string[]): void
}>()

const { t } = useI18n()
const listId = useId()
const inputEl = ref<HTMLInputElement>()
const draft = ref('')
const error = ref('')
const composing = ref(false)

const availableSuggestions = computed(() =>
  props.suggestions.filter(
    (suggestion) => !props.modelValue.some((tag) => tag.toLowerCase() === suggestion.toLowerCase()),
  ),
)

function addTags(raw: string): void {
  if (props.disabled) return
  const parts = raw
    .split(/[,\n，;；]+/)
    .map((part) => part.trim())
    .filter(Boolean)
  if (parts.length === 0) return

  const next = [...props.modelValue]
  error.value = ''
  for (const part of parts) {
    if (Array.from(part).length > props.maxLength) {
      error.value = t('projects.tagTooLong', { max: props.maxLength })
      continue
    }
    if (next.some((tag) => tag.toLowerCase() === part.toLowerCase())) {
      error.value = t('projects.tagDuplicate')
      continue
    }
    if (next.length >= props.max) {
      error.value = t('projects.tagLimitReached', { max: props.max })
      break
    }
    next.push(part)
  }

  if (next.length !== props.modelValue.length) {
    emit('update:modelValue', next)
  }
  draft.value = ''
}

function removeAt(index: number): void {
  if (props.disabled || index < 0 || index >= props.modelValue.length) return
  const next = props.modelValue.slice()
  next.splice(index, 1)
  error.value = ''
  emit('update:modelValue', next)
}

function onKeydown(event: KeyboardEvent): void {
  if (composing.value) return
  if (event.key === 'Enter') {
    if (!draft.value.trim()) return
    event.preventDefault()
    addTags(draft.value)
    return
  }
  if (event.key === ',' || event.key === '，') {
    if (!draft.value.trim()) return
    event.preventDefault()
    addTags(draft.value)
    return
  }
  if (event.key === 'Backspace' && !draft.value) {
    removeAt(props.modelValue.length - 1)
  }
}

function onPaste(event: ClipboardEvent): void {
  const text = event.clipboardData?.getData('text') ?? ''
  if (!/[,\n，;；]/.test(text)) return
  event.preventDefault()
  addTags(text)
}

function onBlur(): void {
  if (draft.value.trim()) addTags(draft.value)
}

function focus(): void {
  inputEl.value?.focus()
}

defineExpose({ focus })
</script>

<template>
  <div class="tag-input" :class="{ 'tag-input--error': hasError }" @click="focus">
    <span v-for="(tag, index) in modelValue" :key="tag" class="tag-chip">
      <span class="tag-chip-text">{{ tag }}</span>
      <button
        type="button"
        class="tag-chip-remove"
        :disabled="disabled"
        :aria-label="t('projects.tagRemoveAria', { tag })"
        @click.stop="removeAt(index)"
      >×</button>
    </span>
    <input
      :id="inputId"
      ref="inputEl"
      v-model="draft"
      class="tag-input-field"
      type="text"
      autocomplete="off"
      :list="listId"
      :placeholder="modelValue.length === 0 ? placeholder : ''"
      :disabled="disabled || modelValue.length >= max"
      @keydown="onKeydown"
      @paste="onPaste"
      @blur="onBlur"
      @compositionstart="composing = true"
      @compositionend="composing = false"
    />
    <datalist :id="listId">
      <option v-for="suggestion in availableSuggestions" :key="suggestion" :value="suggestion" />
    </datalist>
  </div>
  <span v-if="error" class="tag-input-error" role="alert">{{ error }}</span>
</template>

<style scoped>
.tag-input {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
  width: 100%;
  min-height: 42px;
  padding: 6px 9px;
  background: var(--color-inset);
  border: 1px solid var(--color-border);
  border-radius: var(--rounded);
  cursor: text;
  transition: border-color var(--duration-fast), box-shadow var(--duration-fast);
}

.tag-input:focus-within {
  border-color: var(--color-primary);
  box-shadow: 0 0 0 3px var(--color-primary-soft);
}

.tag-input--error {
  border-color: var(--color-red);
}

.tag-input--error:focus-within {
  border-color: var(--color-red);
  box-shadow: 0 0 0 3px var(--color-red-soft);
}

.tag-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 100%;
  padding: 4px 5px 4px 10px;
  border-radius: 999px;
  background: var(--color-card-2);
  border: 1px solid var(--color-border);
  color: var(--color-text);
  font-size: 0.86rem;
  line-height: 1.45;
}

.tag-chip-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tag-chip-remove {
  border: 0;
  background: transparent;
  color: var(--color-faint);
  cursor: pointer;
  font-size: 1rem;
  line-height: 1;
  padding: 0 4px;
  border-radius: 999px;
}

.tag-chip-remove:hover {
  color: var(--color-red);
}

.tag-chip-remove:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.tag-input-field {
  flex: 1 1 8rem;
  min-width: 6rem;
  height: 30px;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--color-text);
  font-family: var(--font-sans);
  font-size: 0.88rem;
}

.tag-input-field::placeholder {
  color: var(--color-faint);
}

.tag-input-field:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.tag-input-error {
  font-size: 0.75rem;
  color: var(--color-red);
}
</style>
