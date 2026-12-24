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
import { beforeEach, describe, expect, test, vi } from 'vitest'

import { useTopNavLinks } from '../use-top-nav-links'

const { useStatusMock } = vi.hoisted(() => ({
  useStatusMock: vi.fn(),
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: useStatusMock,
}))

function docsLinkWith(docsLink?: string) {
  useStatusMock.mockReturnValue({
    status: docsLink === undefined ? {} : { docs_link: docsLink },
    loading: false,
    error: null,
  })
}

function findDocsLink() {
  const { result } = renderHook(() => useTopNavLinks())
  return result.current.find((link) => link.title === 'Docs')
}

// The navigation must keep operators inside this deployment unless an
// administrator explicitly configured an absolute docs URL. Treating every
// override as external opened same-site documentation in a new tab.
describe('docs navigation link', () => {
  beforeEach(() => {
    useStatusMock.mockReset()
  })

  test('falls back to the site docs route when nothing is configured', () => {
    docsLinkWith(undefined)

    const link = findDocsLink()
    expect(link?.href).toBe('/docs')
    expect(link?.external).toBeFalsy()
  })

  test('keeps a same-site docs path internal', () => {
    docsLinkWith('/docs/guide/pricing')

    expect(findDocsLink()).toMatchObject({
      href: '/docs/guide/pricing',
      external: false,
    })
  })

  test('only marks absolute URLs as external', () => {
    docsLinkWith('https://docs.example.com/guide')

    expect(findDocsLink()).toMatchObject({
      href: 'https://docs.example.com/guide',
      external: true,
    })
  })
})
