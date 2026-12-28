import { http, type ApiError, type HttpOptions } from './http'

export interface BranchWorkspace {
  projectId: string
  targetBranch: string
  branches: string[]
  updatedAt?: string
}

export interface BranchWorkspaceMergeInput {
  branches: string[]
  params?: Record<string, string>
}

export interface BranchWorkspaceMergeResult {
  runId: string
  targetBranch: string
  mergeCommit: string
  mergedBranches: string[]
  changed: boolean
  workspace: BranchWorkspace
}

/** Extra fields carried by branch-workspace error envelopes. */
export interface BranchWorkspaceApiError extends ApiError {
  failedBranch?: string
  conflicts?: string[]
  branch?: string
}

export function getBranchWorkspace(projectId: string, options?: HttpOptions): Promise<BranchWorkspace> {
  return http.get<BranchWorkspace>(
    `/api/projects/${encodeURIComponent(projectId)}/branch-workspace`,
    { ...options, throwOnUnauthorized: true },
  )
}

export function mergeBranchWorkspace(
  projectId: string,
  input: BranchWorkspaceMergeInput,
  options?: HttpOptions,
): Promise<BranchWorkspaceMergeResult> {
  return http.post<BranchWorkspaceMergeResult>(
    `/api/projects/${encodeURIComponent(projectId)}/branch-workspace/merge-run`,
    input,
    { ...options, throwOnUnauthorized: true },
  )
}
