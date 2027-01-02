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
import { beforeEach, describe, expect, test, vi } from 'vitest'

import { getBusinessCompanies, getSalesCustomers } from '../api'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))

vi.mock('@/lib/api', () => ({
  api: { get: (...args: unknown[]) => get(...args) },
}))

beforeEach(() => {
  get.mockReset()
})

function companyPage(ids: number[]) {
  return {
    data: {
      success: true,
      data: {
        items: ids.map((id) => ({ id, name: `Company ${id}` })),
        total: 105,
      },
    },
  }
}

describe('business list endpoints', () => {
  test('getBusinessCompanies loads every page so companies past the first page are selectable', async () => {
    get.mockResolvedValueOnce(companyPage(Array.from({ length: 100 }, (_, i) => i + 1)))
    get.mockResolvedValueOnce(companyPage([101, 102, 103, 104, 105]))

    const companies = await getBusinessCompanies()

    expect(companies).toHaveLength(105)
    expect(get).toHaveBeenCalledTimes(2)
    expect(get).toHaveBeenNthCalledWith(1, '/api/business/companies', {
      params: { p: 1, page_size: 100 },
    })
    expect(get).toHaveBeenNthCalledWith(2, '/api/business/companies', {
      params: { p: 2, page_size: 100 },
    })
  })

  test('getSalesCustomers loads every page of assigned customers', async () => {
    get.mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          items: Array.from({ length: 100 }, (_, i) => ({
            id: i + 1,
            name: `Customer ${i + 1}`,
          })),
          total: 105,
        },
      },
    })
    get.mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          items: [
            { id: 101, name: 'Customer 101' },
            { id: 102, name: 'Customer 102' },
            { id: 103, name: 'Customer 103' },
            { id: 104, name: 'Customer 104' },
            { id: 105, name: 'Customer 105' },
          ],
          total: 105,
        },
      },
    })

    const customers = await getSalesCustomers()

    expect(customers).toHaveLength(105)
    expect(get).toHaveBeenCalledTimes(2)
    expect(get).toHaveBeenNthCalledWith(2, '/api/business/sales/customers', {
      params: { p: 2, page_size: 100 },
    })
  })
})
