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
import { useQuery } from '@tanstack/react-query'
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  Coins,
  Download,
  Gauge,
  Hash,
  Layers,
  Percent,
  Upload,
  Zap,
  type LucideIcon,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type { IconBadgeTone } from '@/components/ui/icon-badge'
import { getDashboardPerfMetricsSummary } from '@/features/performance-metrics/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import { safeDivide } from '../lib/stats'
import type { AnalyticsMetric } from '../types'

interface StatCardConfig {
  key: string
  title: string
  description: string
  icon: LucideIcon
  iconTone: IconBadgeTone
  getValue: (stat: Record<string, number>, days?: number) => number
}

export function useModelStatCardsConfig(): StatCardConfig[] {
  const { t } = useTranslation()

  return [
    {
      key: 'count',
      title: t('Total Count'),
      description: t('Statistical count'),
      icon: Hash,
      iconTone: 'info',
      getValue: (stat) => stat?.rpm ?? 0,
    },
    {
      key: 'quota',
      title: t('Total Quota'),
      description: t('Statistical quota'),
      icon: Coins,
      iconTone: 'success',
      getValue: (stat) => stat?.quota ?? 0,
    },
    {
      key: 'tokens',
      title: t('Total Tokens'),
      description: t('Statistical tokens'),
      icon: Layers,
      iconTone: 'chart-4',
      getValue: (stat) => stat?.tpm ?? 0,
    },
    {
      key: 'inputTokens',
      title: t('Input Tokens'),
      description: t('Statistical tokens'),
      icon: ArrowDownToLine,
      iconTone: 'chart-1',
      getValue: (stat) => stat?.promptTokens ?? 0,
    },
    {
      key: 'outputTokens',
      title: t('Output Tokens'),
      description: t('Statistical tokens'),
      icon: ArrowUpFromLine,
      iconTone: 'chart-2',
      getValue: (stat) => stat?.completionTokens ?? 0,
    },
    {
      key: 'cacheRead',
      title: t('Cache Read'),
      description: t('Statistical tokens'),
      icon: Download,
      iconTone: 'chart-3',
      getValue: (stat) => stat?.cacheRead ?? 0,
    },
    {
      key: 'cacheCreation',
      title: t('Cache Write'),
      description: t('Statistical tokens'),
      icon: Upload,
      iconTone: 'chart-5',
      getValue: (stat) => stat?.cacheCreation ?? 0,
    },
    {
      key: 'avgRpm',
      title: t('Average RPM'),
      description: t('Requests per minute'),
      icon: Gauge,
      iconTone: 'chart-2',
      getValue: (stat, timeRangeMinutes = 1) =>
        safeDivide(stat?.rpm ?? 0, timeRangeMinutes),
    },
    {
      key: 'avgTpm',
      title: t('Average TPM'),
      description: t('Tokens per minute'),
      icon: Zap,
      iconTone: 'warning',
      getValue: (stat, timeRangeMinutes = 1) =>
        safeDivide(stat?.tpm ?? 0, timeRangeMinutes),
    },
  ]
}

export function useUsageMetrics(): Record<
  AnalyticsMetric,
  {
    title: string
    icon: LucideIcon
    tone: IconBadgeTone
  }
> {
  const { t } = useTranslation()
  return {
    quota: { title: t('Total consumed'), icon: Coins, tone: 'success' },
    requests: { title: t('Requests'), icon: Hash, tone: 'info' },
    tokens: { title: t('Tokens'), icon: Layers, tone: 'chart-4' },
    cacheRead: { title: t('Cache Read'), icon: Download, tone: 'chart-3' },
    cacheWrite: { title: t('Cache Write'), icon: Upload, tone: 'chart-5' },
    cacheRate: { title: t('Cache rate'), icon: Percent, tone: 'info' },
  }
}

const PERFORMANCE_WINDOW_HOURS = 24
const TOP_MODEL_LIMIT = 6

export function useDashboardPerformance() {
  const query = useQuery({
    queryKey: ['dashboard-perf-metrics-summary', PERFORMANCE_WINDOW_HOURS],
    queryFn: async () =>
      requireServerSuccess(
        await getDashboardPerfMetricsSummary(PERFORMANCE_WINDOW_HOURS)
      ),
    staleTime: 60_000,
    retry: false,
  })
  return {
    query,
    summary: query.data?.data.summary,
    topModels: query.data?.data.models?.slice(0, TOP_MODEL_LIMIT) ?? [],
  }
}
