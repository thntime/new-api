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

import {
  CHANNEL_PROVIDER_PRESENTATION,
  CHANNEL_TYPE_GEMINI_VEO,
  CHANNEL_TYPE_OPTIONS,
  CHANNEL_TYPE_SENSENOVA,
  CHANNEL_TYPES,
  MODEL_FETCHABLE_TYPES,
} from '../../constants'
import { CHANNEL_TYPE_DEFAULTS } from '../channel-type-defaults'
import { getChannelTypeIcon } from '../channel-utils'

describe('Gemini Veo channel registration', () => {
  test('registers the type id, label, display order and presentation', () => {
    expect(CHANNEL_TYPE_GEMINI_VEO).toBe(96)
    expect(CHANNEL_TYPES[CHANNEL_TYPE_GEMINI_VEO]).toBe('Gemini Veo')
    expect(
      CHANNEL_TYPE_OPTIONS.find(
        (item) => item.value === CHANNEL_TYPE_GEMINI_VEO
      )
    ).toStrictEqual({ value: CHANNEL_TYPE_GEMINI_VEO, label: 'Gemini Veo' })
    // Sits right before SenseNova (97) so the selector keeps ascending ids.
    expect(
      CHANNEL_TYPE_OPTIONS.findIndex(
        (item) => item.value === CHANNEL_TYPE_GEMINI_VEO
      ) + 1
    ).toBe(
      CHANNEL_TYPE_OPTIONS.findIndex(
        (item) => item.value === CHANNEL_TYPE_SENSENOVA
      )
    )
    expect(
      CHANNEL_PROVIDER_PRESENTATION[CHANNEL_TYPE_GEMINI_VEO]?.descriptionKey
    ).toBe('Connect to Gemini Veo image and video generation services')
  })

  test('maps the channel type to the Gemini lobe icon', () => {
    expect(getChannelTypeIcon(CHANNEL_TYPE_GEMINI_VEO)).toBe('Gemini')
  })

  test('stays out of model discovery and declares no default Base URL', () => {
    expect(MODEL_FETCHABLE_TYPES.has(CHANNEL_TYPE_GEMINI_VEO)).toBe(false)
    expect(
      CHANNEL_TYPE_DEFAULTS[CHANNEL_TYPE_GEMINI_VEO]?.base_url
    ).toBeUndefined()
  })
})
