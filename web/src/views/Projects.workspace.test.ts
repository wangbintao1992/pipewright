import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import Projects from './Projects.vue'
import { useSessionStore } from '../stores/session'
import { listProjects, createProject, updateProject, type Project } from '../api/projects'
import { listCredentials } from '../api/credentials'
import { listRefs, listCommits } from '../api/refs'
import { getBranchWorkspace, mergeBranchWorkspace } from '../api/branchWorkspace'
import { triggerManual } from '../api/runs'
import { getParameters } from '../api/parameters'
import { HttpError } from '../api/http'
import { resetOnboarding } from '../composables/useOnboarding'

const navigation = vi.hoisted(() => ({ replace: vi.fn(), push: vi.fn() }))
const route = reactive<{ query: Record<string, string> }>({ query: {} })
vi.mock('vue-router', () => ({ useRouter: () => navigation, useRoute: () => route }))
vi.mock('../api/projects', () => ({ listProjects: vi.fn(), createProject: vi.fn(), updateProject: vi.fn(), deleteProject: vi.fn(), testClone: vi.fn() }))
vi.mock('../api/credentials', () => ({ listCredentials: vi.fn(), createCredential: vi.fn() }))
vi.mock('../api/refs', () => ({ listRefs: vi.fn(), listCommits: vi.fn() }))
vi.mock('../api/recentBranches', () => ({ listRecentBranches: vi.fn(async () => []) }))
vi.mock('../api/branchWorkspace', () => ({ getBranchWorkspace: vi.fn(), mergeBranchWorkspace: vi.fn() }))
vi.mock('../api/runs', () => ({ triggerManual: vi.fn() }))
vi.mock('../api/parameters', () => ({ getParameters: vi.fn(), validateParamValues: () => null }))

const project: Project = {
  id: 'a', name: 'Backend App', repoUrl: 'https://internal.example/backend', defaultBranch: 'main',
  credentialId: 'c', credentialName: 'Credential', pacEnabled: false, prStatusEnabled: false,
  tags: [], lastRunStatus: null, targetServers: [], createdAt: '2026-10-05', updatedAt: '2026-10-05',
}
let wrapper: VueWrapper | undefined
const stubs = { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' }, Teleport: true }

beforeEach(() => {
  setActivePinia(createPinia())
  useSessionStore().setUser({ username: 'admin', multiTenant: false })
  vi.clearAllMocks(); localStorage.clear(); resetOnboarding(); route.query = {}
  vi.mocked(listProjects).mockResolvedValue([project])
  vi.mocked(listCredentials).mockResolvedValue([{ id: 'c', name: 'credential', type: 'git_token', scope: '', username: '', maskedValue: 'masked', createdAt: 'now', lastUsedAt: null }])
  vi.mocked(getParameters).mockResolvedValue([])
  vi.mocked(listRefs).mockResolvedValue({
    branches: [{ name: 'feature/a', commit: '1' }, { name: 'feature/b', commit: '2' }, { name: 'feature/c', commit: '3' }],
    tags: [],
  })
  vi.mocked(listCommits).mockResolvedValue([])
  vi.mocked(createProject).mockResolvedValue({ ...project, id: 'new' })
  vi.mocked(updateProject).mockResolvedValue(project)
  vi.mocked(getBranchWorkspace).mockResolvedValue({ projectId: 'a', targetBranch: 'test', branches: ['feature/a'] })
  vi.mocked(mergeBranchWorkspace).mockResolvedValue({
    runId: 'run-w', targetBranch: 'test', mergeCommit: 'abc', mergedBranches: ['feature/a', 'feature/b'], changed: true,
    workspace: { projectId: 'a', targetBranch: 'test', branches: ['feature/a', 'feature/b'] },
  })
})

afterEach(() => { wrapper?.unmount(); wrapper = undefined })

async function openModal() {
  wrapper = mount(Projects, { global: { stubs } })
  await flushPromises()
  await wrapper.get('.project-card .action-btn--run').trigger('click')
  await flushPromises()
  return wrapper
}

describe('multi-branch workspace trigger modal', () => {
  it('shows workspace branches and other repo branches, merges selected branches into test and opens the run', async () => {
    const view = await openModal()
    const box = view.get('.workspace-branches')
    expect(box.text()).toContain('当前工作区已有分支')
    expect(box.text()).toContain('仓库其他分支')
    expect(box.text()).toContain('合并目标：test')

    const check = (branch: string) => box.findAll('.branch-check').find((label) => label.text().includes(branch))!.find('input')
    expect((check('feature/a').element as HTMLInputElement).checked).toBe(true)
    expect((check('feature/b').element as HTMLInputElement).checked).toBe(false)
    await check('feature/b').setValue(true)
    expect(view.get('.modal-footer button[type=submit]').text()).toContain('合并并部署到 test')

    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(mergeBranchWorkspace).toHaveBeenCalledWith('a', { branches: ['feature/a', 'feature/b'] }, expect.any(Object))
    expect(triggerManual).not.toHaveBeenCalled()
    expect(navigation.push).toHaveBeenCalledWith('/runs/run-w')
  })

  it('shows merge failure with conflicted files and does not navigate or close', async () => {
    const apiErr = { code: 'merge_conflict', message: '自动合并失败', failedBranch: 'feature/b', conflicts: ['src/shared.ts', 'src/config.ts'] }
    vi.mocked(mergeBranchWorkspace).mockRejectedValue(new HttpError(409, apiErr as never, 'conflict'))
    const view = await openModal()
    const box = view.get('.workspace-branches')
    const checkB = box.findAll('.branch-check').find((label) => label.text().includes('feature/b'))!.find('input')
    await checkB.setValue(true)
    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('合并失败')
    expect(view.text()).toContain('src/shared.ts')
    expect(view.text()).toContain('src/config.ts')
    expect(navigation.push).not.toHaveBeenCalled()
    expect(view.find('.modal-form').exists()).toBe(true)
  })

  it('merges a single selected branch into test', async () => {
    const view = await openModal()
    vi.mocked(mergeBranchWorkspace).mockResolvedValue({
      runId: 'run-one', targetBranch: 'test', mergeCommit: 'def', mergedBranches: ['feature/a'], changed: true,
      workspace: { projectId: 'a', targetBranch: 'test', branches: ['feature/a'] },
    })
    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(mergeBranchWorkspace).toHaveBeenCalledWith('a', { branches: ['feature/a'] }, expect.any(Object))
    expect(triggerManual).not.toHaveBeenCalled()
    expect(navigation.push).toHaveBeenCalledWith('/runs/run-one')
  })

  it('keeps direct manual trigger when no workspace branch is selected', async () => {
    vi.mocked(getBranchWorkspace).mockResolvedValue({ projectId: 'a', targetBranch: 'test', branches: [] })
    vi.mocked(triggerManual).mockResolvedValue({ id: 'run-old' } as never)
    const view = await openModal()
    const checkA = view.get('.workspace-branches').findAll('.branch-check').find((label) => label.text().includes('feature/a'))!.find('input')
    await checkA.setValue(true)
    await checkA.setValue(false)
    await view.get('.modal-form').trigger('submit')
    await flushPromises()
    expect(triggerManual).toHaveBeenCalledTimes(1)
    expect(mergeBranchWorkspace).not.toHaveBeenCalled()
    expect(navigation.push).toHaveBeenCalledWith('/runs/run-old')
  })
})
