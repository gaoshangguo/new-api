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
import { renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import type { NavGroup } from '@/components/layout/types'
import { useAuthStore } from '@/stores/auth-store'

import { useSidebarConfig, useIsSidebarModuleVisible } from '../use-sidebar-config'

const { useStatusMock } = vi.hoisted(() => ({
  useStatusMock: vi.fn(),
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: useStatusMock,
}))

const navGroups: NavGroup[] = [
  {
    id: 'chat',
    title: 'Chat',
    items: [
      { title: 'Playground', url: '/playground' },
      { title: 'Chat', type: 'chat-presets' },
    ],
  },
  {
    id: 'general',
    title: 'General',
    items: [{ title: 'API Keys', url: '/keys' }],
  },
]

function adminSidebar(serialized: string | null) {
  useStatusMock.mockReturnValue({
    status: serialized === null ? {} : { SidebarModulesAdmin: serialized },
    loading: false,
    error: null,
  })
}

function visibleGroupIds() {
  const { result } = renderHook(() => useSidebarConfig(navGroups))
  return result.current.map((group) => group.id)
}

function logIn(sidebarModules?: string) {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'alice',
    role: 1,
    sidebar_modules: sidebarModules,
  })
}

// The chat workspace ships hidden in this deployment's default sidebar: the
// console is where operators work, and Playground/Chat duplicated the model
// page. Admin configuration is authoritative, so a user preference must never
// resurrect the group, and an explicit admin configuration must.
describe('default sidebar hides the chat workspace', () => {
  beforeEach(() => {
    useStatusMock.mockReset()
    useAuthStore.getState().auth.reset()
  })

  afterEach(() => {
    useAuthStore.getState().auth.reset()
  })

  test('omits the chat group and its two entries when nothing is configured', () => {
    adminSidebar(null)
    logIn()

    expect(visibleGroupIds()).toEqual(['general'])
    const { result } = renderHook(() => useIsSidebarModuleVisible('/playground'))
    expect(result.current).toBe(false)
  })

  test('cannot be re-enabled by a user preference', () => {
    adminSidebar(null)
    logIn(JSON.stringify({ chat: { enabled: true, playground: true, chat: true } }))

    expect(visibleGroupIds()).toEqual(['general'])
  })

  test('returns both entries when an administrator enables the area', () => {
    adminSidebar(
      JSON.stringify({ chat: { enabled: true, playground: true, chat: true } })
    )
    logIn()

    expect(visibleGroupIds()).toEqual(['chat', 'general'])
  })

  test('keeps the area hidden when an administrator disabled the section', () => {
    adminSidebar(
      JSON.stringify({
        chat: { enabled: false, playground: true, chat: true },
      })
    )
    logIn()

    expect(visibleGroupIds()).toEqual(['general'])
  })
})
