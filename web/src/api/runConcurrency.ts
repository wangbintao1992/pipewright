/**
 * Global pipeline concurrency API.
 *
 * GET /api/settings/run-concurrency → current custom/effective limit + running/queued counts
 * PUT /api/settings/run-concurrency → save custom limit (0 = follow env/default)
 *
 * Effective admission is min(global limit, per-project limit). Per-project limits remain
 * configured in the project's concurrency panel.
 */

import { http, type HttpOptions } from './http'

export const RUN_CONCURRENCY_MAX = 128

export type RunConcurrencySource = 'custom' | 'environment' | 'default'

export interface RunConcurrencyConfig {
  /** 0 = follow PIPEWRIGHT_MAX_CONCURRENT / default worker count. */
  maxConcurrent: number
  effectiveMaxConcurrent: number
  source: RunConcurrencySource
  running: number
  queued: number
  updatedAt?: string
}

export interface SaveRunConcurrencyInput {
  maxConcurrent: number
}

export async function getRunConcurrency(options?: HttpOptions): Promise<RunConcurrencyConfig> {
  return http.get<RunConcurrencyConfig>('/api/settings/run-concurrency', { ...options, throwOnUnauthorized: true })
}

export async function saveRunConcurrency(input: SaveRunConcurrencyInput, options?: HttpOptions): Promise<RunConcurrencyConfig> {
  return http.put<RunConcurrencyConfig>('/api/settings/run-concurrency', input, { ...options, throwOnUnauthorized: true })
}
