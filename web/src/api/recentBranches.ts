/**
 * Recent trigger branches for a project.
 *
 * GET /api/projects/{id}/recent-branches → { branches: [{ branch, lastUsedAt }] }
 *
 * Used by the manual trigger/deploy dialog as quick-fill suggestions.
 */
import { http, type HttpOptions } from './http'

export interface RecentBranch {
  branch: string
  lastUsedAt: string
}

export async function listRecentBranches(projectId: string, options?: HttpOptions): Promise<RecentBranch[]> {
  const result = await http.get<{ branches: RecentBranch[] }>(
    `/api/projects/${projectId}/recent-branches`,
    { ...options, throwOnUnauthorized: true },
  )
  return result.branches ?? []
}
