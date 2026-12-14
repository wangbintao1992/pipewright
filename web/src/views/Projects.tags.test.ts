import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import Projects from './Projects.vue'
import { useSessionStore } from '../stores/session'
import { listProjects, createProject, updateProject, type Project } from '../api/projects'
import { listCredentials } from '../api/credentials'
import { listRefs, listCommits } from '../api/refs'
import { listRecentBranches } from '../api/recentBranches'
import { getParameters } from '../api/parameters'
import { resetOnboarding } from '../composables/useOnboarding'

const navigation = vi.hoisted(() => ({ replace: vi.fn(), push: vi.fn() }))
const route = reactive<{ query: Record<string, string> }>({ query: {} })
vi.mock('vue-router', () => ({ useRouter: () => navigation, useRoute: () => route }))
vi.mock('../api/projects', () => ({ listProjects: vi.fn(), createProject: vi.fn(), updateProject: vi.fn(), deleteProject: vi.fn(), testClone: vi.fn() }))
vi.mock('../api/credentials', () => ({ listCredentials: vi.fn(), createCredential: vi.fn() }))
vi.mock('../api/refs', () => ({ listRefs: vi.fn(), listCommits: vi.fn() }))
vi.mock('../api/recentBranches', () => ({ listRecentBranches: vi.fn(async () => []) }))
vi.mock('../api/runs', () => ({ triggerManual: vi.fn() }))
vi.mock('../api/parameters', () => ({ getParameters: vi.fn(), validateParamValues: () => null }))

const base: Project = {
  id: 'a', name: 'Backend App', repoUrl: 'https://internal.example/backend', defaultBranch: 'main',
  credentialId: 'c', credentialName: 'Credential', pacEnabled: false, prStatusEnabled: false,
  tags: ['backend', 'prod'], lastRunStatus: null, targetServers: [], createdAt: '2026-10-05', updatedAt: '2026-10-05',
}
const frontend: Project = {
  ...base, id: 'b', name: 'Frontend App', repoUrl: 'https://internal.example/frontend', tags: ['frontend'],
}
let wrapper: VueWrapper | undefined
const stubs = { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' }, Teleport: true }

beforeEach(() => {
  setActivePinia(createPinia())
  useSessionStore().setUser({ username: 'admin', multiTenant: false })
  vi.clearAllMocks(); localStorage.clear(); resetOnboarding(); route.query = {}
  vi.mocked(listProjects).mockResolvedValue([base, frontend])
  vi.mocked(listCredentials).mockResolvedValue([{ id: 'c', name: 'credential', type: 'git_token', scope: '', username: '', maskedValue: 'masked', createdAt: 'now', lastUsedAt: null }])
  vi.mocked(getParameters).mockResolvedValue([])
  vi.mocked(listRefs).mockResolvedValue({ branches: [], tags: [] })
  vi.mocked(listCommits).mockResolvedValue([])
  vi.mocked(createProject).mockResolvedValue({ ...base, id: 'new' })
  vi.mocked(updateProject).mockResolvedValue(base)
})

afterEach(() => { wrapper?.unmount(); wrapper = undefined })

async function open() {
  wrapper = mount(Projects, { global: { stubs } })
  await flushPromises()
  return wrapper
}

describe('project tags', () => {
  it('loads the full project page and filters by all selected tags (AND)', async () => {
    const view = await open()
    expect(listProjects).toHaveBeenCalledWith(expect.anything(), 500)
    expect(view.findAll('.project-card')).toHaveLength(2)
    expect(view.text()).toContain('backend')
    expect(view.text()).toContain('frontend')

    const chip = (tag: string) => view.findAll('.tag-filter-chip').find((button) => button.text() === tag)!
    await chip('backend').trigger('click')
    expect(view.findAll('.project-card')).toHaveLength(1)
    expect(view.find('.project-card').text()).toContain('Backend App')

    await chip('prod').trigger('click')
    expect(view.findAll('.project-card')).toHaveLength(1)

    await chip('frontend').trigger('click')
    expect(view.findAll('.project-card')).toHaveLength(0)
    expect(view.text()).toContain('没有匹配的项目')

    await view.get('.tag-filter-clear').trigger('click')
    expect(view.findAll('.project-card')).toHaveLength(2)
  })

  it('adds multiple tags while creating a project', async () => {
    const view = await open()
    await view.get('.page-header .btn-primary').trigger('click')
    await view.get('#proj-name').setValue('Tagged')
    await view.get('#proj-repo').setValue('https://internal.example/tagged')
    await view.get('#proj-cred').trigger('click')
    await view.get('[role="option"]').trigger('click')

    const tags = view.get('#proj-tags')
    await tags.setValue('backend')
    await tags.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    const nextTags = view.get('#proj-tags')
    await nextTags.setValue('支付')
    await nextTags.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(view.findAll('.tag-chip')).toHaveLength(2)
    expect(view.findAll('.tag-chip')).toHaveLength(2)

    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(createProject).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Tagged', tags: ['backend', '支付'] }),
      expect.any(Object),
    )
  })

  it('keeps existing tags in the edit dialog and only sends them when changed', async () => {
    const view = await open()
    const rename = view.findAll('button').find((button) => button.attributes('aria-label')?.includes('重命名'))!
    await rename.trigger('click')
    expect(view.get('#rename-tags').element.parentElement?.textContent).toContain('backend')

    await view.get('#rename-input').setValue('Renamed')
    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(updateProject).toHaveBeenCalledWith('a', { name: 'Renamed' }, undefined, expect.any(Object))

    vi.mocked(updateProject).mockClear()
    const renameAgain = view.findAll('button').find((button) => button.attributes('aria-label')?.includes('重命名'))!
    await renameAgain.trigger('click')
    const tags = view.get('#rename-tags')
    await tags.setValue('ops')
    await tags.trigger('keydown', { key: 'Enter' })
    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(updateProject).toHaveBeenCalledWith('a', { name: 'Backend App', tags: ['backend', 'prod', 'ops'] }, undefined, expect.any(Object))
  })

  it('prefills the last deployed branch and offers up to three recent branch choices', async () => {
    vi.mocked(listRecentBranches).mockResolvedValue([
      { branch: 'release/last', lastUsedAt: '2026-12-14T10:00:00Z' },
      { branch: 'develop', lastUsedAt: '2026-12-13T10:00:00Z' },
      { branch: 'feature/x', lastUsedAt: '2026-12-12T10:00:00Z' },
      { branch: 'fourth', lastUsedAt: '2026-12-11T10:00:00Z' },
    ])
    const view = await open()
    await view.get('.project-card .action-btn--run').trigger('click')
    await flushPromises()
    expect((view.get('#trigger-branch').element as HTMLInputElement).value).toBe('release/last')
    const chips = view.findAll('.recent-branch')
    expect(chips).toHaveLength(3)
    expect(chips.map((chip) => chip.text())).toEqual(['release/last', 'develop', 'feature/x'])

    await chips[1].trigger('click')
    expect((view.get('#trigger-branch').element as HTMLInputElement).value).toBe('develop')
    expect(view.get('#trigger-branch').classes()).not.toContain('field-input--error')
  })
})
