// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import ResourceList from './ResourceList.vue'

const base = { title: '智能体', nodes: [{ id: 'alpha', label: 'alpha' }], emptyText: '还没有 Agent，请创建或导入一个。' }

describe('ResourceList empty copy', () => {
  it('shows the empty text when there are no items and no search', () => {
    const w = mount(ResourceList, { props: { ...base, nodes: [] }, global: { stubs: { Icon: true } } })
    expect(w.get('[data-testid="resource-list-empty"]').text()).toBe('还没有 Agent，请创建或导入一个。')
  })

  it('a search with no match shows the no-match text, not the empty text', async () => {
    const w = mount(ResourceList, { props: { ...base, noMatchText: '无匹配 Agent' }, global: { stubs: { Icon: true } } })
    await w.get('input[type="search"]').setValue('zzz')
    expect(w.get('[data-testid="resource-list-empty"]').text()).toBe('无匹配 Agent')
  })

  it('lists without a no-match message keep their empty text while searching', async () => {
    const w = mount(ResourceList, { props: base, global: { stubs: { Icon: true } } })
    await w.get('input[type="search"]').setValue('zzz')
    expect(w.get('[data-testid="resource-list-empty"]').text()).toBe('还没有 Agent，请创建或导入一个。')
  })
})
