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
import { CalendarDays } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { IconBadge } from '@/components/ui/icon-badge'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getUserQuotaDates } from '@/features/dashboard/api'
import {
  TIME_GRANULARITY_OPTIONS,
  USAGE_METRICS,
} from '@/features/dashboard/constants'
import {
  useModelStatCardsConfig,
  useUsageMetrics,
} from '@/features/dashboard/hooks/use-dashboard-config'
import { buildQueryParams, getDefaultDays } from '@/features/dashboard/lib'
import {
  cacheRate,
  calculateDashboardStats,
  formatCacheRate,
  formatUsageCount,
} from '@/features/dashboard/lib/stats'
import type {
  AnalyticsMetric,
  DashboardFilters,
  QuotaDataItem,
  UsageMetric,
  UsageRange,
  UsageTotals,
} from '@/features/dashboard/types'
import { toIntlLocale } from '@/i18n/languages'
import dayjs from '@/lib/dayjs'
import {
  formatCompactNumber,
  formatLogQuota,
  formatNumber,
  formatQuota,
} from '@/lib/format'
import { computeTimeRange, type TimeGranularity } from '@/lib/time'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

const ANALYTICS_METRICS = [...USAGE_METRICS, 'cacheRate'] as const

type LogStatCardsAnalyticsProps = {
  totals: UsageTotals
  range: UsageRange
  scope: string
} & (
  | {
      granularity: TimeGranularity
      metric: AnalyticsMetric
      onMetricChange: (metric: AnalyticsMetric) => void
    }
  | {
      granularity?: never
      metric: UsageMetric
      onMetricChange: (metric: UsageMetric) => void
    }
)

type LogStatCardsLegacyProps = {
  totals?: never
  range?: never
  scope?: never
  granularity?: never
  metric?: never
  onMetricChange?: never
  filters?: DashboardFilters
  onDataUpdate?: (data: QuotaDataItem[], loading: boolean) => void
}

type LogStatCardsProps = LogStatCardsAnalyticsProps | LogStatCardsLegacyProps

export function LogStatCards(props: LogStatCardsProps) {
  if (props.totals === undefined) {
    return (
      <LegacyLogStatCards
        filters={props.filters}
        onDataUpdate={props.onDataUpdate}
      />
    )
  }
  return <AnalyticsLogStatCards {...props} />
}

function AnalyticsLogStatCards(props: LogStatCardsAnalyticsProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const metrics = useUsageMetrics()
  const totals = props.totals
  const rate = formatCacheRate(cacheRate(totals), locale)
  const keys = props.granularity ? ANALYTICS_METRICS : USAGE_METRICS
  const minutes = (props.range.end_timestamp - props.range.start_timestamp) / 60
  const granularity = TIME_GRANULARITY_OPTIONS.find(
    (option) => option.value === props.granularity
  )
  const start = dayjs.unix(props.range.start_timestamp)
  const end = dayjs.unix(props.range.end_timestamp)
  const caption = (key: AnalyticsMetric) => {
    if (key === 'cacheRate') return t('Based on input tokens')
    if (key === 'cacheRead' && !props.granularity) {
      return `${metrics.cacheRate.title} ${rate}`
    }
    if (key === 'requests' || key === 'tokens') {
      if (minutes <= 0) return '—'
      const rate = totals[key] / minutes
      const average =
        rate > 0 && rate < 0.01
          ? `<${formatNumber(0.01, locale)}`
          : formatNumber(rate, locale)
      return `${key === 'requests' ? t('Average RPM') : t('Average TPM')} ${average}`
    }
    if (!totals.requests) return '—'
    const average = totals[key] / totals.requests
    const value =
      key === 'quota' ? formatLogQuota(average) : formatNumber(average, locale)
    return `${t('Per request')} ${value}`
  }
  const tokenBreakdown = [
    {
      key: 'inputTokens',
      label: t('Input Tokens'),
      value: totals.promptTokens,
    },
    {
      key: 'outputTokens',
      label: t('Output Tokens'),
      value: totals.completionTokens,
    },
  ]

  return (
    <div className='@container space-y-2'>
      <div className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs'>
        <span
          className='text-foreground max-w-full truncate font-medium'
          title={props.scope}
        >
          {props.scope}
        </span>
        <CalendarDays aria-hidden className='size-3.5' />
        <span className='tabular-nums'>
          {start.format('YYYY-MM-DD HH:mm')} – {end.format('YYYY-MM-DD HH:mm')}
        </span>
        {granularity && <span>· {t(granularity.label)}</span>}
        <span className='sm:ml-auto'>{t('Hourly totals may be delayed.')}</span>
      </div>
      <Tabs
        value={props.metric}
        onValueChange={(key) => {
          if (key === 'cacheRate') {
            if (props.granularity) props.onMetricChange(key)
            return
          }
          props.onMetricChange(key as UsageMetric)
        }}
      >
        <TabsList
          aria-label={granularity ? t('Usage metric') : t('Flow width metric')}
          className={cn(
            'grid w-full grid-cols-2 gap-2 bg-transparent p-0 group-data-horizontal/tabs:h-auto',
            props.granularity
              ? '@lg:grid-cols-3 @4xl:grid-cols-6'
              : '@3xl:grid-cols-5'
          )}
        >
          {keys.map((key) => {
            const { title, icon: Icon, tone } = metrics[key]
            let full = rate
            let display = rate
            if (key === 'quota') {
              full = formatLogQuota(totals.quota)
              display = formatQuota(totals.quota)
            } else if (key !== 'cacheRate') {
              full = formatNumber(totals[key], locale)
              display = formatUsageCount(totals[key], locale)
            }
            const description = caption(key)
            return (
              <TabsTrigger
                key={key}
                value={key}
                aria-label={title}
                aria-description={`${full} · ${description}`}
                title={`${title} · ${full}`}
                className={cn(
                  'bg-card text-foreground border-border hover:bg-muted/40 data-active:border-primary/65 data-active:bg-primary/5 dark:data-active:border-primary/65 dark:data-active:bg-primary/10 h-full min-w-0 flex-col items-start justify-start gap-1 rounded-[min(1.25rem,var(--radius)*2.25)] px-3 py-2.5 text-left whitespace-normal @3xl:py-3 @6xl:px-4',
                  !props.granularity &&
                    key === 'quota' &&
                    'col-span-2 flex-row flex-wrap items-center justify-between gap-x-2 @3xl:col-span-1 @3xl:flex-col @3xl:flex-nowrap @3xl:items-start @3xl:justify-start'
                )}
              >
                <span className='text-muted-foreground flex items-center gap-1.5 text-xs leading-4 font-medium tracking-wide @5xl:gap-2 @5xl:tracking-wider'>
                  <IconBadge tone={tone} size='stat' className='rounded-full'>
                    <Icon aria-hidden />
                  </IconBadge>
                  {title}
                  {(key === 'cacheRead' || key === 'cacheWrite') &&
                    ` · ${t('Tokens')}`}
                </span>
                <span className='text-foreground max-w-full truncate font-mono text-lg leading-tight font-bold tracking-tight tabular-nums @lg:text-xl @5xl:text-2xl @5xl:leading-normal'>
                  {display}
                </span>
                <span className='text-muted-foreground/85 text-xs font-normal break-words tabular-nums'>
                  {description}
                </span>
              </TabsTrigger>
            )
          })}
        </TabsList>
      </Tabs>
      <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
        {tokenBreakdown.map((item) => {
          const value = item.value
          const full = value === undefined ? '—' : formatNumber(value, locale)
          const display =
            value === undefined ? '—' : formatUsageCount(value, locale)
          return (
            <span
              key={item.key}
              role='group'
              aria-label={item.label}
              title={full}
              className='flex items-center gap-1.5'
            >
              <span>{item.label}</span>
              <b className='text-foreground font-mono font-semibold tabular-nums'>
                {display}
              </b>
            </span>
          )
        })}
      </div>
    </div>
  )
}

const MAX_INLINE_STAT_CHARS = 7

function formatStatNumber(value: number, locale: Intl.LocalesArgument) {
  const fullValue = formatNumber(value, locale)
  const displayValue =
    fullValue.length > MAX_INLINE_STAT_CHARS
      ? formatCompactNumber(value, locale)
      : fullValue

  return {
    displayValue,
    fullValue,
  }
}

function LegacyLogStatCards(props: {
  filters?: DashboardFilters
  onDataUpdate?: (data: QuotaDataItem[], loading: boolean) => void
}) {
  const { i18n } = useTranslation()
  const statCardsConfig = useModelStatCardsConfig()
  const user = useAuthStore((state) => state.auth.user)
  const isAdmin = !!(user?.role && user.role >= 10)
  const [stats, setStats] = useState<ReturnType<
    typeof calculateDashboardStats
  > | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const [timeRangeMinutes, setTimeRangeMinutes] = useState(0)

  const { filters, onDataUpdate } = props

  useEffect(() => {
    const abortController = new AbortController()
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setLoading(true)

    setError(false)
    onDataUpdate?.([], true)

    const timeRange = computeTimeRange(
      getDefaultDays(filters?.time_granularity),
      filters?.start_timestamp,
      filters?.end_timestamp
    )
    const timeDiff = (timeRange.end_timestamp - timeRange.start_timestamp) / 60
    setTimeRangeMinutes(timeDiff)

    void getUserQuotaDates(buildQueryParams(timeRange, filters), isAdmin)
      .then((res) => {
        if (abortController.signal.aborted) return
        const data = res?.data || []
        setStats(calculateDashboardStats(data))
        onDataUpdate?.(data, false)
      })
      .catch(() => {
        if (abortController.signal.aborted) return
        setStats(null)
        setError(true)
        onDataUpdate?.([], false)
      })
      .finally(() => {
        if (!abortController.signal.aborted) {
          setLoading(false)
        }
      })

    return () => {
      abortController.abort()
    }
  }, [filters, isAdmin, onDataUpdate])

  const adaptedStats = {
    rpm: stats?.totalCount ?? 0,
    quota: stats?.totalQuota ?? 0,
    tpm: stats?.totalTokens ?? 0,
    promptTokens: stats?.totalPromptTokens ?? 0,
    completionTokens: stats?.totalCompletionTokens ?? 0,
    cacheRead: stats?.totalCacheReadTokens ?? 0,
    cacheCreation: stats?.totalCacheCreationTokens ?? 0,
  }

  const items = statCardsConfig.map((config) => {
    const rawValue = config.getValue(adaptedStats, timeRangeMinutes)
    const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
    const isTokenBreakdownCard =
      config.key === 'inputTokens' || config.key === 'outputTokens'
    const missingTokenBreakdown =
      stats !== null && !stats.hasCompleteTokenBreakdown && isTokenBreakdownCard
    const formatted =
      config.key === 'quota'
        ? {
            displayValue: formatQuota(rawValue),
            fullValue: formatQuota(rawValue),
          }
        : formatStatNumber(rawValue, locale)

    return {
      key: config.key,
      title: config.title,
      value: missingTokenBreakdown ? '—' : formatted.displayValue,
      fullValue: missingTokenBreakdown ? '—' : formatted.fullValue,
      desc: config.description,
      icon: config.icon,
      iconTone: config.iconTone,
    }
  })

  return (
    <div className='overflow-hidden rounded-lg border'>
      <div className='divide-border/60 grid min-w-0 grid-cols-2 divide-x sm:grid-cols-3 lg:grid-cols-5 xl:grid-cols-9'>
        {items.map((it, idx) => {
          const Icon = it.icon
          let valueContent
          if (loading) {
            valueContent = (
              <div className='mt-1 flex flex-col gap-1 sm:mt-2 sm:gap-1.5'>
                <Skeleton className='h-5 w-16 sm:h-7 sm:w-20' />
                <Skeleton className='hidden h-3.5 w-28 md:block' />
              </div>
            )
          } else if (error) {
            valueContent = (
              <>
                <div className='text-muted-foreground mt-1 font-mono text-base leading-tight font-bold tracking-tight tabular-nums sm:mt-2 sm:text-2xl sm:leading-normal'>
                  --
                </div>
                <div className='text-muted-foreground/40 mt-1 hidden text-xs md:block'>
                  {it.desc}
                </div>
              </>
            )
          } else {
            valueContent = (
              <>
                <div
                  className='text-foreground mt-1 max-w-full truncate font-mono text-base leading-tight font-bold tracking-tight tabular-nums sm:mt-2 sm:text-2xl sm:leading-normal'
                  title={it.fullValue}
                >
                  {it.value}
                </div>
                <div className='text-muted-foreground/60 mt-1 hidden text-xs md:block'>
                  {it.desc}
                </div>
              </>
            )
          }

          return (
            <div
              key={it.key}
              role='group'
              aria-label={it.title}
              aria-busy={loading}
              className={cn(
                'min-w-0 px-2.5 py-1.5 sm:px-3 sm:py-4 xl:px-4',
                idx === items.length - 1 &&
                  items.length % 2 !== 0 &&
                  'col-span-2 sm:col-span-1'
              )}
            >
              <div className='flex min-w-0 items-center gap-1.5 sm:gap-2'>
                <IconBadge
                  tone={it.iconTone}
                  size='stat'
                  className='size-4 rounded-sm sm:size-7 sm:rounded-md [&>svg]:size-2.5 sm:[&>svg]:size-3.5'
                >
                  <Icon />
                </IconBadge>
                <div
                  className='text-muted-foreground truncate text-[11px] leading-4 font-medium tracking-wide uppercase sm:text-xs sm:tracking-wider'
                  title={it.title}
                >
                  {it.title}
                </div>
              </div>

              {valueContent}
            </div>
          )
        })}
      </div>
      {/*<p className='text-muted-foreground border-t px-3 py-2 text-xs'>*/}
      {/*  {t(*/}
      {/*    'Cache usage is recorded only after the upgrade; historical data is not backfilled.'*/}
      {/*  )}*/}
      {/*</p>*/}
    </div>
  )
}
