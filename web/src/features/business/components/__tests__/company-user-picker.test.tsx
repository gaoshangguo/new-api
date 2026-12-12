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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, test, vi } from 'vitest'

import { CompanyUserPicker } from '../company-user-picker'
import type { CompanyUserCandidate } from '../../api'

const candidates: CompanyUserCandidate[] = [
  {
    id: 1,
    username: 'free-user',
    display_name: 'Free User',
    email: 'free@example.com',
    status: 1,
    company_id: 0,
    company_name: '',
    is_owner: false,
  },
  {
    id: 2,
    username: 'bound-user',
    display_name: 'Bound User',
    email: '',
    status: 1,
    company_id: 9,
    company_name: 'Other Enterprise',
    is_owner: false,
  },
  {
    id: 3,
    username: 'roster-user',
    display_name: 'Roster User',
    email: '',
    status: 1,
    company_id: 7,
    company_name: 'Edited Enterprise',
    is_owner: false,
  },
]

vi.mock('../../api', () => ({
  searchCompanyUserCandidates: vi.fn(async () => candidates),
}))

function Harness(props: {
  initialSelected?: number[]
  ownerUserId?: number
  companyId?: number
}) {
  const [selected, setSelected] = useState(props.initialSelected ?? [])
  return (
    <CompanyUserPicker
      label='Enterprise members'
      companyId={props.companyId}
      ownerUserId={props.ownerUserId}
      selectedUserIds={selected}
      onSelectedUserIdsChange={setSelected}
    />
  )
}

function renderPicker(props: Parameters<typeof Harness>[0] = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <Harness {...props} />
    </QueryClientProvider>
  )
}

describe('CompanyUserPicker', () => {
  test('checks an unbound account and lists it as a removable selection', async () => {
    const user = userEvent.setup()
    renderPicker()

    const option = await screen.findByRole('checkbox', {
      name: /Free User/,
    })
    expect(option).not.toBeChecked()

    await user.click(option)
    expect(option).toBeChecked()
    expect(screen.getByRole('button', { name: 'Remove' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Remove' }))
    expect(option).not.toBeChecked()
    expect(
      screen.queryByRole('button', { name: 'Remove' })
    ).not.toBeInTheDocument()
  })

  test('disables an account bound to another enterprise and explains why', async () => {
    renderPicker()

    const option = await screen.findByRole('checkbox', { name: /Bound User/ })
    expect(option).toHaveAttribute('aria-disabled', 'true')
    expect(option).toHaveAttribute('data-disabled')
    expect(
      screen.getByText('Already belongs to Other Enterprise')
    ).toBeInTheDocument()
  })

  test('keeps the current enterprise members selectable while editing', async () => {
    const user = userEvent.setup()
    renderPicker({ companyId: 7 })

    const option = await screen.findByRole('checkbox', { name: /Roster User/ })
    expect(option).toBeEnabled()

    await user.click(option)
    expect(option).toBeChecked()
  })

  test('renders the owner checked and locked so it cannot be dropped', async () => {
    renderPicker({ ownerUserId: 1, companyId: 7 })

    const option = await screen.findByRole('checkbox', { name: /Free User/ })
    expect(option).toBeChecked()
    expect(option).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.queryByRole('button', { name: 'Remove' })
    ).not.toBeInTheDocument()
  })
})
