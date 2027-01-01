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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import { ChannelHealthSection } from '../channel-health-section'
import { defaultRequestPolicySettings, type HealthSettings } from '../defaults'

let client: QueryClient

beforeEach(() => {
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
})

afterEach(() => {
  cleanup()
  client.clear()
})

function show(defaultValues: HealthSettings = defaultRequestPolicySettings) {
  render(
    <QueryClientProvider client={client}>
      <ChannelHealthSection defaultValues={defaultValues} />
    </QueryClientProvider>
  )
}

function formItemOf(control: HTMLElement) {
  return control.closest('[data-slot=form-item]')
}

describe('channel health layout', () => {
  it('starts with an empty plan list and an add control', () => {
    show()
    const options = screen.getByRole('group', {
      name: 'Scheduled test options',
    })
    expect(within(options).queryByRole('combobox')).not.toBeInTheDocument()
    expect(
      within(options).getByRole('button', { name: 'Add schedule' })
    ).toBeVisible()
    expect(
      within(options).getByRole('spinbutton', {
        name: 'Test interval (minutes)',
      })
    ).toBeVisible()
    expect(
      within(options).getByRole('spinbutton', {
        name: 'Recovery interval (minutes)',
      })
    ).toHaveValue(0)
    expect(
      within(options).queryByRole('spinbutton', {
        name: 'Channel test concurrency',
      })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('group', { name: /^Scheduled test options \d+$/ })
    ).not.toBeInTheDocument()
  })

  it('shows the legacy single mode as one schedule row', () => {
    show({
      ...defaultRequestPolicySettings,
      'monitor_setting.auto_test_channel_enabled': true,
      'monitor_setting.channel_test_mode': 'passive_recovery',
      'monitor_setting.auto_test_channel_minutes': 60,
    })
    const row = screen.getByRole('group', {
      name: 'Scheduled test options 1',
    })
    expect(within(row).getByRole('combobox')).toHaveTextContent(
      'Check channels awaiting recovery only'
    )
    expect(
      within(row).getByRole('spinbutton', { name: 'Test interval (minutes)' })
    ).toHaveValue(60)
  })

  it('does not migrate a legacy mode when the switch is off', () => {
    show({
      ...defaultRequestPolicySettings,
      'monitor_setting.auto_test_channel_enabled': false,
      'monitor_setting.channel_test_mode': 'passive_recovery',
      'monitor_setting.auto_test_channel_minutes': 60,
    })
    expect(
      screen.queryByRole('group', { name: /^Scheduled test options \d+$/ })
    ).not.toBeInTheDocument()
  })

  it('shows every saved schedule with its own mode and interval', () => {
    show({
      ...defaultRequestPolicySettings,
      'monitor_setting.auto_test_channel_enabled': true,
      'monitor_setting.channel_test_schedules': JSON.stringify([
        { mode: 'scheduled_all', interval_minutes: 720 },
        { mode: 'passive_recovery', interval_minutes: 60 },
      ]),
    })
    const rows = screen.getAllByRole('group', {
      name: /^Scheduled test options \d+$/,
    })
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByRole('combobox')).toHaveTextContent(
      'Actively check all channels'
    )
    expect(
      within(rows[0]).getByRole('spinbutton', {
        name: 'Test interval (minutes)',
      })
    ).toHaveValue(720)
    expect(within(rows[1]).getByRole('combobox')).toHaveTextContent(
      'Check channels awaiting recovery only'
    )
    expect(
      within(rows[1]).getByRole('spinbutton', {
        name: 'Test interval (minutes)',
      })
    ).toHaveValue(60)
  })

  it('adds a schedule with a fresh mode and removes it', async () => {
    const user = userEvent.setup()
    show()
    const options = screen.getByRole('group', {
      name: 'Scheduled test options',
    })
    const add = within(options).getByRole('button', { name: 'Add schedule' })

    await user.click(add)
    await user.click(add)
    const rows = screen.getAllByRole('group', {
      name: /^Scheduled test options \d+$/,
    })
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByRole('combobox')).toHaveTextContent(
      'Actively check all channels'
    )
    expect(within(rows[1]).getByRole('combobox')).toHaveTextContent(
      'Actively check auto-disable-enabled channels'
    )

    await user.click(within(rows[1]).getByRole('button', { name: 'Remove 2' }))
    expect(
      screen.getAllByRole('group', { name: /^Scheduled test options \d+$/ })
    ).toHaveLength(1)
  })

  it('keeps long mode names inside one narrow column and lets the selection wrap', async () => {
    const user = userEvent.setup()
    show()
    const options = screen.getByRole('group', {
      name: 'Scheduled test options',
    })
    await user.click(
      within(options).getByRole('button', { name: 'Add schedule' })
    )
    const row = screen.getByRole('group', { name: 'Scheduled test options 1' })
    const trigger = within(row).getByRole('combobox')
    expect(options).toHaveClass('grid-cols-1', 'lg:grid-cols-2')
    expect(trigger).toHaveClass(
      'whitespace-normal',
      'data-[size=default]:h-auto'
    )
  })

  it('marks every switch row as full width so it never shares a grid row with an input', () => {
    show()
    for (const name of [
      'Scheduled channel tests',
      'Re-enable on success',
      'Disable on failure',
    ]) {
      expect(formItemOf(screen.getByRole('switch', { name }))).toHaveAttribute(
        'data-settings-form-span',
        'full'
      )
    }
  })

  it('lays out the auto-disable switch, inputs and keyword list in one shared grid', () => {
    show()
    const grid = formItemOf(
      screen.getByRole('switch', { name: 'Disable on failure' })
    )?.parentElement
    expect(grid).toHaveAttribute('data-settings-form-span', 'full')
    for (const control of [
      screen.getByRole('spinbutton', {
        name: 'Health check timeout threshold (seconds)',
      }),
      screen.getByRole('textbox', { name: 'Auto-disable status codes' }),
      screen.getByRole('textbox', { name: 'Failure keywords' }),
      screen.getByRole('spinbutton', { name: 'Failure window (minutes)' }),
      screen.getByRole('spinbutton', {
        name: 'Consecutive failures to disable',
      }),
    ]) {
      expect(formItemOf(control)?.parentElement).toBe(grid)
    }
  })

  it('shows the failure window and consecutive failure count defaults', () => {
    show()
    expect(
      screen.getByRole('spinbutton', { name: 'Failure window (minutes)' })
    ).toHaveValue(10)
    expect(
      screen.getByRole('spinbutton', {
        name: 'Consecutive failures to disable',
      })
    ).toHaveValue(1)
  })
})
