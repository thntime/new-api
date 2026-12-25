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
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { LogStatCards } from '../log-stat-cards'

describe('LogStatCards token breakdown', () => {
  beforeEach(() => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'dashboard-admin',
      role: 10,
      quota: 0,
      used_quota: 0,
      request_count: 0,
    })
  })

  afterEach(() => {
    useAuthStore.setState(useAuthStore.getInitialState(), true)
  })

  it('renders input and output cards beside total tokens', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: [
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
        ],
      },
    })

    render(<LogStatCards />)

    await waitFor(() => {
      expect(
        screen.getByRole('group', { name: 'Input Tokens' })
      ).toHaveTextContent('1,200')
    })
    expect(
      screen.getByRole('group', { name: 'Output Tokens' })
    ).toHaveTextContent('300')
    expect(
      screen.getByRole('group', { name: 'Total Tokens' })
    ).toHaveTextContent('1,500')
    expect(screen.getAllByRole('group')).toHaveLength(9)
    expect(api.get).toHaveBeenCalledWith('/api/data', expect.anything())
  })

  it('shows a dash instead of a fake zero for legacy rows', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: [
          {
            created_at: 3600,
            token_used: 1_500,
            cache_read_tokens: 100,
            count: 1,
            quota: 10,
          },
        ],
      },
    })

    render(<LogStatCards />)

    await waitFor(() => {
      expect(
        screen.getByRole('group', { name: 'Input Tokens' })
      ).toHaveTextContent('—')
    })
    expect(
      screen.getByRole('group', { name: 'Output Tokens' })
    ).toHaveTextContent('—')
    expect(
      screen.getByRole('group', { name: 'Total Tokens' })
    ).toHaveTextContent('1,500')
  })
})
