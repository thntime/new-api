/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { formatCompactNumber, formatNumber } from '@/lib/format'

import type {
  DashboardFilters,
  QuotaDataItem,
  UsageRange,
  UsageTotals,
} from '../types'

/**
 * Safe division: handles NaN and Infinity cases
 */
export function safeDivide(
  value: number,
  divisor: number,
  precision: number = 3
): number {
  const result = value / divisor
  if (isNaN(result) || !isFinite(result)) return 0
  const factor = Math.pow(10, precision)
  return Math.round(result * factor) / factor
}

export function emptyUsage(): UsageTotals {
  return {
    quota: 0,
    requests: 0,
    tokens: 0,
    cacheRead: 0,
    cacheWrite: 0,
    inputTokens: 0,
    rateReadTokens: 0,
  }
}

function numeric(value: number | undefined): number {
  const n = Number(value)
  return Number.isFinite(n) ? n : 0
}

// Totals are marked here instead of adding an enumerable flag, so the public
// UsageTotals shape stays compatible with the upstream analytics contract.
const incompleteTokenBreakdown = new WeakSet<UsageTotals>()

// Cache counters are reported separately and can overlap prompt tokens.
export function usageValues(
  row: Omit<QuotaDataItem, 'created_at'>
): UsageTotals {
  const input = numeric(row.input_tokens)
  const read = row.cache_rate_read_tokens
  const measured =
    input > 0 && typeof read === 'number' && read >= 0 && read <= input
  const tokenUsed = numeric(row.token_used)
  const promptTokens = numeric(row.prompt_tokens)
  const completionTokens = numeric(row.completion_tokens)
  const hasTokenBreakdown =
    row.prompt_tokens != null &&
    row.completion_tokens != null &&
    promptTokens + completionTokens === tokenUsed
  const values: UsageTotals = {
    quota: numeric(row.quota),
    requests: numeric(row.count),
    tokens: tokenUsed,
    cacheRead: Math.max(0, numeric(row.cache_read_tokens)),
    cacheWrite: Math.max(0, numeric(row.cache_creation_tokens)),
    inputTokens: measured ? input : 0,
    rateReadTokens: measured ? read : 0,
  }
  if (hasTokenBreakdown) {
    values.promptTokens = promptTokens
    values.completionTokens = completionTokens
  } else {
    incompleteTokenBreakdown.add(values)
  }
  return values
}

export function addUsage(total: UsageTotals, values: UsageTotals): void {
  total.quota += values.quota
  total.requests += values.requests
  total.tokens += values.tokens
  total.cacheRead += values.cacheRead
  total.cacheWrite += values.cacheWrite
  total.inputTokens += values.inputTokens
  total.rateReadTokens += values.rateReadTokens
  if (
    values.promptTokens === undefined ||
    values.completionTokens === undefined
  ) {
    if (!incompleteTokenBreakdown.has(total)) {
      incompleteTokenBreakdown.add(total)
      delete total.promptTokens
      delete total.completionTokens
    }
    return
  }
  if (incompleteTokenBreakdown.has(total)) return
  total.promptTokens = (total.promptTokens ?? 0) + values.promptTokens
  total.completionTokens =
    (total.completionTokens ?? 0) + values.completionTokens
}

// Only abbreviate aggregate counts. Rates, table cells and tooltips stay precise.
export function formatUsageCount(
  value: number,
  locale?: Intl.LocalesArgument
): string {
  return value >= 10_000
    ? formatCompactNumber(value, locale)
    : formatNumber(value, locale)
}

export function cacheRate(totals: UsageTotals): number | null {
  if (totals.inputTokens <= 0) return null
  return (totals.rateReadTokens / totals.inputTokens) * 100
}

export function formatCacheRate(
  rate: number | null,
  locale?: Intl.LocalesArgument
): string {
  if (rate == null || !Number.isFinite(rate)) return '—'
  if (rate > 0 && rate < 0.01) return `<${formatNumber(0.01, locale)}%`
  if (rate > 99.99 && rate < 100) return `>${formatNumber(99.99, locale)}%`
  return `${formatNumber(rate, locale)}%`
}

// quota_data timestamps are the start of an hour, including the current
// partial hour. A rolling day contains exactly 24 such buckets.
export function dashboardTimeRange(
  days: number,
  filters?: DashboardFilters
): UsageRange {
  const end = Math.floor(
    (filters?.end_timestamp?.getTime() ?? Date.now()) / 1000
  )
  const firstHour = filters?.start_timestamp
    ? Math.floor(filters.start_timestamp.getTime() / 3600000)
    : Math.floor(end / 3600) - days * 24 + 1
  return { start_timestamp: firstHour * 3600, end_timestamp: end }
}

/**
 * Calculate aggregated statistics from quota data
 */
export function calculateDashboardStats(data: QuotaDataItem[]) {
  return data.reduce(
    (acc, item) => {
      const cacheRead = item.cache_read_tokens ?? 0
      const cacheCreation = item.cache_creation_tokens ?? 0
      const tokenUsed = Number(item.token_used) || 0
      const hasTokenBreakdownFields =
        item.prompt_tokens != null && item.completion_tokens != null
      const promptTokens = Number(item.prompt_tokens) || 0
      const completionTokens = Number(item.completion_tokens) || 0
      return {
        totalQuota: acc.totalQuota + (Number(item.quota) || 0),
        totalCount: acc.totalCount + (Number(item.count) || 0),
        totalTokens: acc.totalTokens + tokenUsed,
        totalPromptTokens: acc.totalPromptTokens + promptTokens,
        totalCompletionTokens: acc.totalCompletionTokens + completionTokens,
        totalCacheReadTokens:
          acc.totalCacheReadTokens +
          (Number.isFinite(cacheRead) ? Math.max(0, cacheRead) : 0),
        totalCacheCreationTokens:
          acc.totalCacheCreationTokens +
          (Number.isFinite(cacheCreation) ? Math.max(0, cacheCreation) : 0),
        hasCompleteTokenBreakdown:
          acc.hasCompleteTokenBreakdown &&
          hasTokenBreakdownFields &&
          promptTokens + completionTokens === tokenUsed,
      }
    },
    {
      totalQuota: 0,
      totalCount: 0,
      totalTokens: 0,
      totalPromptTokens: 0,
      totalCompletionTokens: 0,
      totalCacheReadTokens: 0,
      totalCacheCreationTokens: 0,
      hasCompleteTokenBreakdown: true,
    }
  )
}
