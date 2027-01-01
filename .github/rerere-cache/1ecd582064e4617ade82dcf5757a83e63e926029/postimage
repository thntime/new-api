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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMemo, useRef, useEffect } from 'react'
import { useFieldArray, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { parseHttpStatusCodeRules } from '@/lib/http-status-code-rules'

import {
  SettingsControlChildren,
  SettingsControlGroup,
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useSystemOptions } from '../hooks/use-system-options'
import { safeNumberFieldProps } from '../utils/numeric-field'
import type { HealthSettings } from './defaults'
import { useSavePolicy } from './use-save-policy'

const numericString = z.string().refine((value) => {
  const trimmed = value.trim()
  if (!trimmed) return true
  return !Number.isNaN(Number(trimmed)) && Number(trimmed) >= 0
}, 'Enter a non-negative number or leave empty')

const channelTestModes = [
  'scheduled_all',
  'auto_ban_only',
  'passive_recovery',
] as const
type ChannelTestMode = (typeof channelTestModes)[number]
const MAX_CHANNEL_TEST_CONCURRENCY = 32
const MAX_CHANNEL_TEST_INTERVAL_MINUTES = 10080
const DEFAULT_CHANNEL_TEST_INTERVAL_MINUTES = 60
const MAX_AUTO_DISABLE_FAILURE_WINDOW_MINUTES = 1440
const MAX_AUTO_DISABLE_FAILURE_COUNT = 1000

const createChannelHealthSchema = (
  t: (key: string, options?: Record<string, unknown>) => string,
  locale?: string
) =>
  z
    .object({
      ChannelDisableThreshold: numericString,
      AutomaticDisableChannelEnabled: z.boolean(),
      AutomaticEnableChannelEnabled: z.boolean(),
      AutomaticDisableFailureWindowMinutes: z
        .number()
        .int(t('Enter a positive integer'))
        .min(1, t('Window must be between 1 and 1440 minutes'))
        .max(
          MAX_AUTO_DISABLE_FAILURE_WINDOW_MINUTES,
          t('Window must be between 1 and 1440 minutes')
        ),
      AutomaticDisableFailureCount: z
        .number()
        .int(t('Enter a positive integer'))
        .min(1, t('Failure count must be between 1 and 1000'))
        .max(
          MAX_AUTO_DISABLE_FAILURE_COUNT,
          t('Failure count must be between 1 and 1000')
        ),
      AutomaticDisableKeywords: z.string(),
      AutomaticDisableStatusCodes: z.string(),
      monitor_setting: z.object({
        auto_test_channel_enabled: z.boolean(),
        auto_test_channel_minutes: z.coerce
          .number()
          .int()
          .min(1, t('Interval must be at least 1 minute')),
        channel_recovery_minutes: z.coerce
          .number()
          .int(t('Enter a non-negative integer'))
          .min(0, t('Enter a non-negative integer'))
          .max(
            2147483647,
            t('Enter a number no greater than {{max}}', {
              max: formatNumber(2147483647, locale),
            })
          ),
        channel_test_mode: z.enum(channelTestModes),
        channel_test_concurrency: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Channel test concurrency must be between 1 and 32'))
          .max(
            MAX_CHANNEL_TEST_CONCURRENCY,
            t('Channel test concurrency must be between 1 and 32')
          ),
        channel_test_schedules: z.array(
          z.object({
            mode: z.enum(channelTestModes),
            interval_minutes: z.coerce
              .number()
              .int(t('Enter a positive integer'))
              .min(1, t('Interval must be at least 1 minute'))
              .max(
                MAX_CHANNEL_TEST_INTERVAL_MINUTES,
                t('Interval must be at most 10080 minutes')
              ),
          })
        ),
      }),
    })
    .superRefine((values, ctx) => {
      const disableParsed = parseHttpStatusCodeRules(
        values.AutomaticDisableStatusCodes
      )
      if (!disableParsed.ok) {
        ctx.addIssue({
          code: 'custom',
          path: ['AutomaticDisableStatusCodes'],
          message: t('Invalid status code rules: {{tokens}}', {
            tokens: disableParsed.invalidTokens.join(', '),
          }),
        })
      }

      const monitorSetting = values.monitor_setting
      if (
        monitorSetting.auto_test_channel_enabled &&
        monitorSetting.channel_test_schedules.length === 0
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['monitor_setting', 'channel_test_schedules'],
          message: t(
            'Add at least one schedule when scheduled channel tests are enabled'
          ),
        })
      }
      const seenModes = new Set<ChannelTestMode>()
      monitorSetting.channel_test_schedules.forEach((schedule, index) => {
        if (seenModes.has(schedule.mode)) {
          ctx.addIssue({
            code: 'custom',
            path: ['monitor_setting', 'channel_test_schedules', index, 'mode'],
            message: t('Each test mode can only be used once'),
          })
        }
        seenModes.add(schedule.mode)
      })
    })

type ChannelHealthSchema = ReturnType<typeof createChannelHealthSchema>
type ChannelHealthFormValues = z.output<ChannelHealthSchema>
type ChannelHealthFormInput = z.input<ChannelHealthSchema>

type ChannelHealthSectionProps = {
  defaultValues: HealthSettings
}

function normalizeLineEndings(value: string) {
  return value.replaceAll('\r\n', '\n')
}

function normalizeChannelTestMode(value?: string): ChannelTestMode {
  if (value === 'auto_ban_only' || value === 'passive_recovery') {
    return value
  }
  return 'scheduled_all'
}

type ChannelTestSchedule = {
  mode: ChannelTestMode
  interval_minutes: number
}

function isChannelTestMode(value: unknown): value is ChannelTestMode {
  return (
    typeof value === 'string' &&
    (channelTestModes as readonly string[]).includes(value)
  )
}

function parseChannelTestSchedules(value?: string): ChannelTestSchedule[] {
  if (!value) return []
  try {
    const parsed: unknown = JSON.parse(value)
    if (!Array.isArray(parsed)) return []
    const schedules: ChannelTestSchedule[] = []
    for (const item of parsed) {
      if (!item || typeof item !== 'object') continue
      const raw = item as Record<string, unknown>
      const mode = raw.mode
      const interval = Number(raw.interval_minutes)
      if (
        !isChannelTestMode(mode) ||
        !Number.isInteger(interval) ||
        interval < 1 ||
        interval > MAX_CHANNEL_TEST_INTERVAL_MINUTES
      ) {
        continue
      }
      schedules.push({ mode, interval_minutes: interval })
    }
    return schedules
  } catch {
    return []
  }
}

function getEffectiveChannelTestSchedules(
  defaults: ChannelHealthSectionProps['defaultValues']
): ChannelTestSchedule[] {
  const saved = parseChannelTestSchedules(
    defaults['monitor_setting.channel_test_schedules']
  )
  if (saved.length > 0) return saved
  if (!defaults['monitor_setting.auto_test_channel_enabled']) return []
  const rawMinutes = Number(
    defaults['monitor_setting.auto_test_channel_minutes']
  )
  let interval = Math.trunc(rawMinutes)
  if (!Number.isFinite(rawMinutes) || rawMinutes <= 0) {
    interval = 10
  } else {
    interval = Math.min(
      Math.max(interval, 1),
      MAX_CHANNEL_TEST_INTERVAL_MINUTES
    )
  }
  return [
    {
      mode: normalizeChannelTestMode(
        defaults['monitor_setting.channel_test_mode']
      ),
      interval_minutes: interval,
    },
  ]
}

function serializeChannelTestSchedules(schedules: ChannelTestSchedule[]) {
  return JSON.stringify(
    schedules.map((schedule) => ({
      mode: schedule.mode,
      interval_minutes: schedule.interval_minutes,
    }))
  )
}

function getChannelTestModeDescription(
  t: (key: string, options?: Record<string, unknown>) => string,
  mode: ChannelTestMode
) {
  switch (mode) {
    case 'auto_ban_only':
      return t(
        'Periodically checks only channels with auto-disable enabled, excluding manually disabled channels.'
      )
    case 'passive_recovery':
      return t(
        'Does not check healthy channels. It only rechecks auto-disabled channels and restores them after they recover.'
      )
    default:
      return t(
        'Periodically checks all channels except manually disabled ones to detect failures and recover channels automatically.'
      )
  }
}

const buildFormDefaults = (
  defaults: ChannelHealthSectionProps['defaultValues']
): ChannelHealthFormInput => ({
  ChannelDisableThreshold: defaults.ChannelDisableThreshold ?? '',
  AutomaticDisableChannelEnabled: defaults.AutomaticDisableChannelEnabled,
  AutomaticEnableChannelEnabled: defaults.AutomaticEnableChannelEnabled,
  AutomaticDisableFailureWindowMinutes:
    defaults.AutomaticDisableFailureWindowMinutes,
  AutomaticDisableFailureCount: defaults.AutomaticDisableFailureCount,
  AutomaticDisableKeywords: normalizeLineEndings(
    defaults.AutomaticDisableKeywords ?? ''
  ),
  AutomaticDisableStatusCodes: defaults.AutomaticDisableStatusCodes ?? '',
  monitor_setting: {
    auto_test_channel_enabled:
      defaults['monitor_setting.auto_test_channel_enabled'],
    auto_test_channel_minutes:
      defaults['monitor_setting.auto_test_channel_minutes'],
    channel_recovery_minutes:
      defaults['monitor_setting.channel_recovery_minutes'],
    channel_test_mode: normalizeChannelTestMode(
      defaults['monitor_setting.channel_test_mode']
    ),
    channel_test_concurrency:
      defaults['monitor_setting.channel_test_concurrency'],
    channel_test_schedules: getEffectiveChannelTestSchedules(defaults),
  },
})

const normalizeDefaults = (
  defaults: ChannelHealthSectionProps['defaultValues']
): HealthSettings => ({
  ChannelDisableThreshold: (defaults.ChannelDisableThreshold ?? '').trim(),
  AutomaticDisableChannelEnabled: defaults.AutomaticDisableChannelEnabled,
  AutomaticEnableChannelEnabled: defaults.AutomaticEnableChannelEnabled,
  AutomaticDisableFailureWindowMinutes:
    defaults.AutomaticDisableFailureWindowMinutes,
  AutomaticDisableFailureCount: defaults.AutomaticDisableFailureCount,
  AutomaticDisableKeywords: normalizeLineEndings(
    defaults.AutomaticDisableKeywords ?? ''
  ),
  AutomaticDisableStatusCodes: parseHttpStatusCodeRules(
    defaults.AutomaticDisableStatusCodes ?? ''
  ).normalized,
  'monitor_setting.auto_test_channel_enabled':
    defaults['monitor_setting.auto_test_channel_enabled'],
  'monitor_setting.auto_test_channel_minutes':
    defaults['monitor_setting.auto_test_channel_minutes'],
  'monitor_setting.channel_recovery_minutes':
    defaults['monitor_setting.channel_recovery_minutes'],
  'monitor_setting.channel_test_mode': normalizeChannelTestMode(
    defaults['monitor_setting.channel_test_mode']
  ),
  'monitor_setting.channel_test_concurrency':
    defaults['monitor_setting.channel_test_concurrency'],
  'monitor_setting.channel_test_schedules': serializeChannelTestSchedules(
    getEffectiveChannelTestSchedules(defaults)
  ),
})

const normalizeFormValues = (
  values: ChannelHealthFormValues
): HealthSettings => ({
  ChannelDisableThreshold: values.ChannelDisableThreshold.trim(),
  AutomaticDisableChannelEnabled: values.AutomaticDisableChannelEnabled,
  AutomaticEnableChannelEnabled: values.AutomaticEnableChannelEnabled,
  AutomaticDisableFailureWindowMinutes:
    values.AutomaticDisableFailureWindowMinutes,
  AutomaticDisableFailureCount: values.AutomaticDisableFailureCount,
  AutomaticDisableKeywords: normalizeLineEndings(
    values.AutomaticDisableKeywords
  ),
  AutomaticDisableStatusCodes: parseHttpStatusCodeRules(
    values.AutomaticDisableStatusCodes
  ).normalized,
  'monitor_setting.auto_test_channel_enabled':
    values.monitor_setting.auto_test_channel_enabled,
  'monitor_setting.auto_test_channel_minutes':
    values.monitor_setting.auto_test_channel_minutes,
  'monitor_setting.channel_recovery_minutes':
    values.monitor_setting.channel_recovery_minutes,
  'monitor_setting.channel_test_mode': normalizeChannelTestMode(
    values.monitor_setting.channel_test_mode
  ),
  'monitor_setting.channel_test_concurrency':
    values.monitor_setting.channel_test_concurrency,
  'monitor_setting.channel_test_schedules': serializeChannelTestSchedules(
    values.monitor_setting.channel_test_schedules
  ),
})

export function ChannelHealthSection({
  defaultValues,
}: ChannelHealthSectionProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // SettingsPage owns the query. The form edits stored values, never the
  // environment overrides returned alongside them.
  const monitor = useSystemOptions(false).data?.channel_monitor
  const overrides = [
    ...new Set([monitor?.interval_by, monitor?.enabled_by].filter(Boolean)),
  ]
  const updateOption = useSavePolicy()
  const channelHealthSchema = createChannelHealthSchema(t, locale)
  const baselineRef = useRef<HealthSettings>(normalizeDefaults(defaultValues))

  const formDefaults = useMemo(
    () => buildFormDefaults(defaultValues),
    [defaultValues]
  )

  const form = useForm<
    ChannelHealthFormInput,
    unknown,
    ChannelHealthFormValues
  >({
    resolver: zodResolver(channelHealthSchema),
    defaultValues: formDefaults,
  })

  useResetForm(form, formDefaults)
  useEffect(() => {
    baselineRef.current = normalizeDefaults(defaultValues)
  }, [defaultValues])

  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: 'monitor_setting.channel_test_schedules',
  })
  const scheduledEnabled = monitor?.enabled_by
    ? monitor.auto_test_channel_enabled
    : form.watch('monitor_setting.auto_test_channel_enabled')
  const modes = [
    { value: 'scheduled_all', label: t('Actively check all channels') },
    {
      value: 'auto_ban_only',
      label: t('Actively check auto-disable-enabled channels'),
    },
    {
      value: 'passive_recovery',
      label: t('Check channels awaiting recovery only'),
    },
  ]
  const autoDisableStatusCodes = form.watch('AutomaticDisableStatusCodes')
  const channelTestSchedules =
    form.watch('monitor_setting.channel_test_schedules') ?? []
  const nextAvailableChannelTestMode = channelTestModes.find(
    (mode) => !channelTestSchedules.some((schedule) => schedule.mode === mode)
  )
  const channelTestMode = form.watch('monitor_setting.channel_test_mode')
  const recoveryMinutes = Number(
    form.watch('monitor_setting.channel_recovery_minutes')
  )
  const passiveWithOwnInterval =
    channelTestMode === 'passive_recovery' && recoveryMinutes > 0
  const autoDisableParsed = useMemo(
    () => parseHttpStatusCodeRules(autoDisableStatusCodes),
    [autoDisableStatusCodes]
  )

  const onSubmit = async (values: ChannelHealthFormValues) => {
    const normalized = normalizeFormValues(values)
    const updates = (
      Object.keys(normalized) as Array<keyof HealthSettings>
    ).filter((key) => normalized[key] !== baselineRef.current[key])

    if (updates.length === 0) {
      toast.info(t('No changes to save'))
      return
    }

    try {
      await updateOption.mutateAsync(
        Object.fromEntries(updates.map((key) => [key, String(normalized[key])]))
      )
      baselineRef.current = normalized
    } catch (error) {
      handleServerError(error)
    }
  }

  return (
    <SettingsSection title={t('Channel health')}>
      <div className='text-muted-foreground space-y-1 text-sm'>
        {monitor && (
          <div className='space-y-1 wrap-anywhere'>
            <p className='text-foreground font-medium'>
              {t('Effective on this node')} {monitor.node_name}
            </p>
            {monitor.auto_test_channel_enabled ? (
              <p>
                {
                  modes.find((mode) => mode.value === monitor.channel_test_mode)
                    ?.label
                }
                {monitor.channel_test_mode !== 'passive_recovery' && (
                  <>
                    {' '}
                    ·{' '}
                    {t('Active checks every {{minutes}} min', {
                      minutes: formatNumber(
                        monitor.auto_test_channel_minutes,
                        locale
                      ),
                    })}
                  </>
                )}
                {' · '}
                {t('Recovery checks every {{minutes}} min', {
                  minutes: formatNumber(
                    monitor.channel_recovery_minutes,
                    locale
                  ),
                })}
                {' · '}
                {t('Channel test concurrency')}{' '}
                {formatNumber(monitor.channel_test_concurrency, locale)}
              </p>
            ) : (
              <p>{t('Scheduled checks are off')}</p>
            )}
          </div>
        )}
        {monitor && overrides.length > 0 && (
          <Alert className='my-3 wrap-anywhere'>
            <AlertTitle>{t('Legacy environment overrides')}</AlertTitle>
            <AlertDescription>
              {t(
                'The form shows saved settings. Remove {{variables}} from each node after saving and restart the service.',
                { variables: overrides.join(', ') }
              )}
              {monitor.interval_by && (
                <div>
                  {monitor.interval_by} ={' '}
                  {formatNumber(monitor.auto_test_channel_minutes, locale)}
                </div>
              )}
              {monitor.enabled_by && (
                <div>
                  {t('Scheduled channel tests')} ·{' '}
                  {monitor.auto_test_channel_enabled
                    ? t('Enabled')
                    : t('Disabled')}{' '}
                  ({monitor.enabled_by})
                </div>
              )}
            </AlertDescription>
          </Alert>
        )}
        <p>
          {form.watch('AutomaticDisableChannelEnabled')
            ? t(
                'Channels must also enable Auto Ban before automatic disabling can take effect.'
              )
            : t(
                'With these settings, automatic disabling is off for all channels.'
              )}
        </p>
        {form.watch('AutomaticEnableChannelEnabled') && !scheduledEnabled && (
          <p>
            {t(
              'Scheduled recovery is off. Bulk channel tests can still re-enable automatically disabled channels.'
            )}
          </p>
        )}
      </div>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={form.formState.isSubmitting}
          />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>
              {t('Channel health checks')}
            </h4>
            <SettingsFormGrid>
              <SettingsControlGroup>
                <FormField
                  control={form.control}
                  name='monitor_setting.auto_test_channel_enabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Scheduled channel tests')}</FormLabel>
                        <FormDescription>
                          {t(
                            'Run background checks using the selected test mode'
                          )}
                        </FormDescription>
                      </SettingsSwitchContent>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </SettingsSwitchItem>
                  )}
                />

                <SettingsControlChildren
                  role='group'
                  aria-label={t('Scheduled test options')}
                  className='grid grid-cols-1 gap-x-5 gap-y-4 lg:grid-cols-2'
                >
                  <div className='flex flex-wrap items-start justify-between gap-3 lg:col-span-2'>
                    <p className='text-muted-foreground max-w-2xl text-sm'>
                      {t(
                        'Each plan runs on its own interval. Only one channel test can run at a time.'
                      )}
                    </p>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      disabled={!nextAvailableChannelTestMode}
                      onClick={() => {
                        if (!nextAvailableChannelTestMode) return
                        append({
                          mode: nextAvailableChannelTestMode,
                          interval_minutes:
                            DEFAULT_CHANNEL_TEST_INTERVAL_MINUTES,
                        })
                      }}
                    >
                      {t('Add schedule')}
                    </Button>
                  </div>
                  {form.formState.errors.monitor_setting?.channel_test_schedules
                    ?.message ? (
                    <p
                      role='alert'
                      className='text-destructive text-sm lg:col-span-2'
                    >
                      {
                        form.formState.errors.monitor_setting
                          .channel_test_schedules.message
                      }
                    </p>
                  ) : null}
                  {fields.map((field, index) => (
                    <div
                      key={field.id}
                      role='group'
                      aria-label={`${t('Scheduled test options')} ${index + 1}`}
                      className='rounded-lg border p-4 lg:col-span-2'
                    >
                      <div className='grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] lg:items-start'>
                        <FormField
                          control={form.control}
                          name={`monitor_setting.channel_test_schedules.${index}.mode`}
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('Channel test mode')}</FormLabel>
                              <Select
                                items={modes}
                                value={field.value}
                                onValueChange={field.onChange}
                              >
                                <FormControl>
                                  <SelectTrigger className='min-h-8 w-full min-w-0 py-1 whitespace-normal data-[size=default]:h-auto *:data-[slot=select-value]:line-clamp-none'>
                                    <SelectValue />
                                  </SelectTrigger>
                                </FormControl>
                                <SelectContent alignItemWithTrigger={false}>
                                  <SelectGroup>
                                    {modes.map((mode) => (
                                      <SelectItem
                                        key={mode.value}
                                        value={mode.value}
                                        className='*:data-[slot=select-item-text]:min-w-0 *:data-[slot=select-item-text]:whitespace-normal'
                                      >
                                        {mode.label}
                                      </SelectItem>
                                    ))}
                                  </SelectGroup>
                                </SelectContent>
                              </Select>
                              <FormDescription>
                                {getChannelTestModeDescription(t, field.value)}
                              </FormDescription>
                              <FormMessage />
                            </FormItem>
                          )}
                        />

                        <FormField
                          control={form.control}
                          name={`monitor_setting.channel_test_schedules.${index}.interval_minutes`}
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>
                                {t('Test interval (minutes)')}
                              </FormLabel>
                              <FormControl>
                                <Input
                                  type='number'
                                  min={1}
                                  max={MAX_CHANNEL_TEST_INTERVAL_MINUTES}
                                  step={1}
                                  disabled={
                                    channelTestSchedules[index]?.mode ===
                                      'passive_recovery' && recoveryMinutes > 0
                                  }
                                  {...safeNumberFieldProps(field)}
                                />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />

                        <Button
                          type='button'
                          variant='ghost'
                          size='sm'
                          className='justify-self-start lg:mt-7'
                          aria-label={`${t('Remove')} ${index + 1}`}
                          onClick={() => remove(index)}
                        >
                          {t('Remove')}
                        </Button>
                      </div>
                    </div>
                  ))}
                  {fields.length === 0 && (
                    <FormField
                      control={form.control}
                      name='monitor_setting.auto_test_channel_minutes'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('Test interval (minutes)')}</FormLabel>
                          <FormControl>
                            <Input
                              type='number'
                              min={1}
                              step={1}
                              disabled={passiveWithOwnInterval}
                              {...safeNumberFieldProps(field)}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Intervals start when a check begins. Overlapping checks wait for the current run to finish.'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  )}
                  <FormField
                    control={form.control}
                    name='monitor_setting.channel_recovery_minutes'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Recovery interval (minutes)')}
                        </FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            min={0}
                            step={1}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Recheck automatically disabled channels separately. Set to 0 to follow the effective test interval.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </SettingsControlChildren>
              </SettingsControlGroup>

              <FormField
                control={form.control}
                name='monitor_setting.channel_test_concurrency'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Channel test concurrency')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={MAX_CHANNEL_TEST_CONCURRENCY}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Maximum number of channels tested at the same time (1-32)'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticEnableChannelEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Re-enable on success')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Successful scheduled or bulk checks can restore automatically disabled channels. Manually disabled channels stay disabled.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>{t('Auto-disable rules')}</h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='AutomaticDisableChannelEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Disable on failure')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Apply disable rules to upstream request errors and scheduled or bulk health checks'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />

              <FormField
                control={form.control}
                name='ChannelDisableThreshold'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {t('Health check timeout threshold (seconds)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={0}
                        step={1}
                        value={field.value}
                        onChange={(event) => field.onChange(event.target.value)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'With auto-disable on, a slow check can disable eligible channels and prevent recovery even if the request succeeds.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticDisableFailureWindowMinutes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Failure window (minutes)')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={MAX_AUTO_DISABLE_FAILURE_WINDOW_MINUTES}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Only qualifying failures within this rolling window count toward auto-disable. Any successful request resets the count.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticDisableFailureCount'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {t('Consecutive failures to disable')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={MAX_AUTO_DISABLE_FAILURE_COUNT}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'The number of qualifying failures needed within the window before auto-disable.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticDisableStatusCodes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Auto-disable status codes')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t('e.g. 401, 403, 429, 500-599')}
                        value={field.value}
                        onChange={(event) => field.onChange(event.target.value)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Accepts comma-separated status codes and inclusive ranges.'
                      )}{' '}
                      {autoDisableParsed.ok &&
                        autoDisableParsed.normalized &&
                        autoDisableParsed.normalized !== field.value.trim() && (
                          <span className='text-muted-foreground'>
                            {t('Normalized:')} {autoDisableParsed.normalized}
                          </span>
                        )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticDisableKeywords'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Failure keywords')}</FormLabel>
                    <FormControl>
                      <Textarea
                        rows={6}
                        placeholder={t('one keyword per line')}
                        {...field}
                        onChange={(event) => field.onChange(event.target.value)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'If an upstream error contains any of these keywords (case insensitive), the channel will be disabled automatically.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
