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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import spec from '../../../../public/openapi/relay.json'
import { loadApiCatalog } from '@/content/api-reference/catalog'
import { EndpointDocumentation } from '../endpoint-documentation'

afterEach(() => vi.unstubAllGlobals())

test('lists all six WAND operations in the API reference', async () => {
  vi.stubGlobal('fetch', () => Promise.resolve(Response.json(spec)))

  const catalog = await loadApiCatalog()
  const wand = catalog.groups[0]?.categories.find(
    (category) => category.title === '视频生成/WAND Vega'
  )

  expect(wand?.endpoints.map(({ method, path }) => `${method} ${path}`)).toEqual(
    expect.arrayContaining([
      'post /v1/wand/vega-video-liveness',
      'get /v1/wand/vega-video-liveness/{token_id}',
      'post /v1/wand/vega-video-assets',
      'get /v1/wand/vega-video-assets/{id}',
      'post /v1/wand/vega-videos/tasks',
      'get /v1/wand/vega-videos/tasks/{task_id}',
    ])
  )
  expect(wand?.endpoints).toHaveLength(6)
})

test('copies the selected cURL request for asset registration', async () => {
  vi.stubGlobal('fetch', () => Promise.resolve(Response.json(spec)))
  const user = userEvent.setup()
  const catalog = await loadApiCatalog()
  const endpoint = catalog.groups
    .flatMap((group) => group.categories)
    .flatMap((category) => category.endpoints)
    .find(
      ({ path, method }) => path === '/v1/wand/vega-video-assets' && method === 'post'
    )
  if (!endpoint) throw new Error('WAND asset registration is missing')

  render(<EndpointDocumentation endpoint={endpoint} />)

  const nonReal = screen.getByRole('figure', { name: '注册非真人素材' })
  expect(nonReal).toHaveTextContent('"action": "create"')
  expect(nonReal).not.toHaveTextContent('is_real_person')
  const real = screen.getByRole('figure', { name: '注册真人素材' })
  expect(real).toHaveTextContent('"is_real_person": true')
  expect(real).toHaveTextContent('$GROUP_ID')

  await user.click(within(real).getByRole('button', { name: 'Copy to clipboard' }))
  expect(await navigator.clipboard.readText()).toContain('"is_real_person": true')
})
