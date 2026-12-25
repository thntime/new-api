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
import { describe, expect, it } from 'vitest'

import type { QuotaDataItem } from '@/features/dashboard/types'

import { calculateDashboardStats } from '../stats'

describe('calculateDashboardStats', () => {
  it('sums prompt and completion tokens and keeps the total consistent', () => {
    const rows: QuotaDataItem[] = [
      {
        created_at: 3600,
        token_used: 1_500,
        prompt_tokens: 1_200,
        completion_tokens: 300,
        cache_read_tokens: 100,
        cache_creation_tokens: 20,
        count: 3,
        quota: 10,
      },
      {
        created_at: 3600,
        token_used: 500,
        prompt_tokens: 400,
        completion_tokens: 100,
        cache_read_tokens: 50,
        cache_creation_tokens: 5,
        count: 1,
        quota: 5,
      },
    ]

    const stats = calculateDashboardStats(rows)

    expect(stats.totalPromptTokens).toBe(1_600)
    expect(stats.totalCompletionTokens).toBe(400)
    expect(stats.totalTokens).toBe(2_000)
    expect(stats.totalPromptTokens + stats.totalCompletionTokens).toBe(
      stats.totalTokens
    )
    expect(stats.hasCompleteTokenBreakdown).toBe(true)
    expect(stats.totalCount).toBe(4)
    expect(stats.totalQuota).toBe(15)
    expect(stats.totalCacheReadTokens).toBe(150)
    expect(stats.totalCacheCreationTokens).toBe(25)
  })

  it('marks rows without a token breakdown as incomplete', () => {
    const stats = calculateDashboardStats([
      {
        created_at: 3600,
        token_used: 1_500,
        cache_read_tokens: 100,
        count: 1,
        quota: 10,
      },
    ])

    expect(stats.totalTokens).toBe(1_500)
    expect(stats.totalPromptTokens).toBe(0)
    expect(stats.totalCompletionTokens).toBe(0)
    expect(stats.hasCompleteTokenBreakdown).toBe(false)
  })

  it('marks zero-token legacy rows without breakdown fields incomplete', () => {
    const stats = calculateDashboardStats([
      {
        created_at: 3600,
        token_used: 0,
        cache_read_tokens: 0,
        count: 1,
      },
    ])

    expect(stats.hasCompleteTokenBreakdown).toBe(false)
  })

  it('keeps empty and zero-token rows complete', () => {
    expect(calculateDashboardStats([]).hasCompleteTokenBreakdown).toBe(true)
    expect(
      calculateDashboardStats([
        {
          created_at: 3600,
          token_used: 0,
          prompt_tokens: 0,
          completion_tokens: 0,
        },
      ]).hasCompleteTokenBreakdown
    ).toBe(true)
  })
})
