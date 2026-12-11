import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import TagInput from './TagInput.vue'

function mountTags(modelValue: string[] = []) {
  return mount(TagInput, {
    props: {
      modelValue,
      inputId: 'tags',
      suggestions: ['backend', 'frontend', '支付'],
      max: 3,
      maxLength: 8,
      placeholder: '输入标签',
    },
  })
}

describe('TagInput', () => {
  it('adds tags with Enter and comma, trimming and de-duplicating case-insensitively', async () => {
    const wrapper = mountTags()
    const input = wrapper.get('#tags')

    await input.setValue(' backend ')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['backend']])

    await wrapper.setProps({ modelValue: ['backend'] })
    await input.setValue('Backend')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')?.[1]).toBeUndefined()
    expect(wrapper.text()).toContain('标签已存在')

    await input.setValue('frontend')
    await input.trigger('keydown', { key: ',' })
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual([['backend', 'frontend']])
  })

  it('splits pasted comma-separated values', async () => {
    const wrapper = mountTags()
    await wrapper.get('#tags').trigger('paste', {
      clipboardData: { getData: () => 'backend,\nfrontend，支付' },
    })
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['backend', 'frontend', '支付']])
  })

  it('enforces the per-tag length and project tag count', async () => {
    const wrapper = mountTags(['one', 'two'])
    const input = wrapper.get('#tags')

    await input.setValue('123456789')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.text()).toContain('单个标签最多 8 个字符')

    await input.setValue('three')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['one', 'two', 'three']])
    await wrapper.setProps({ modelValue: ['one', 'two', 'three'] })
    expect(input.attributes('disabled')).toBeDefined()
  })

  it('removes chips and supports Backspace on an empty input', async () => {
    const wrapper = mountTags(['backend', 'frontend'])
    await wrapper.findAll('.tag-chip-remove')[0].trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['frontend']])

    await wrapper.setProps({ modelValue: ['frontend'] })
    await wrapper.get('#tags').trigger('keydown', { key: 'Backspace' })
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual([[]])
  })

  it('commits the draft on blur', async () => {
    const wrapper = mountTags()
    const input = wrapper.get('#tags')
    await input.setValue('backend')
    await input.trigger('blur')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['backend']])
  })

  it('does not add on Enter while an IME composition is active', async () => {
    const wrapper = mountTags()
    const input = wrapper.get('#tags')
    await input.trigger('compositionstart')
    await input.setValue('支付')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await input.trigger('compositionend')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['支付']])
  })
})
