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
import { describe, expect, test } from 'vitest'

import { channelSchema } from '../../types'
import {
  CHANNEL_FORM_DEFAULT_VALUES,
  channelFormSchema,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
  transformFormDataToUpdatePayload,
} from '../channel-form'

function form(overrides: Record<string, unknown> = {}) {
  return {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    name: 'ID change channel',
    type: 1,
    key: 'test-key',
    models: 'gpt-4o',
    group: ['default'],
    ...overrides,
  }
}

describe('channel ID form field', () => {
  test('loads the current channel ID for editing', () => {
    const channel = channelSchema.parse({
      id: 42,
      name: 'Existing channel',
      type: 1,
      key: '',
      status: 1,
      created_time: 1,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
      models: 'custom-model',
      group: 'default',
      base_url: 'https://saved.example',
    })
    expect(transformChannelToFormDefaults(channel).channel_id).toBe('42')
    expect(CHANNEL_FORM_DEFAULT_VALUES.channel_id).toBe('')
  })

  test('only sends new_id when the channel ID actually changes', () => {
    const unchanged = transformFormDataToUpdatePayload(form(), 42)
    expect(unchanged.id).toBe(42)
    expect('new_id' in unchanged).toBe(false)
    expect('channel_id' in unchanged).toBe(false)

    const renamed = transformFormDataToUpdatePayload(
      form({ channel_id: ' 77 ' }),
      42
    )
    expect(renamed.id).toBe(42)
    expect(renamed.new_id).toBe(77)
  })

  test('rejects zero, negative, leading-zero and non-numeric channel IDs', () => {
    for (const value of ['0', '-1', '01', 'abc', '1.5']) {
      expect(
        channelFormSchema.safeParse(form({ channel_id: value })).success
      ).toBe(false)
    }
    expect(
      channelFormSchema.safeParse(form({ channel_id: '77' })).success
    ).toBe(true)
  })

  test('create payload never includes channel_id or new_id', () => {
    const payload = transformFormDataToCreatePayload(form({ channel_id: '77' }))
    expect('channel_id' in payload.channel).toBe(false)
    expect('new_id' in payload.channel).toBe(false)
  })
})
