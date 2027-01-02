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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, test } from 'vitest'

import { ComboboxInput } from '../combobox-input'

function Harness() {
  const [value, setValue] = useState('')
  return (
    <ComboboxInput
      options={[{ value: '1', label: 'Acme Corp' }]}
      value={value}
      onValueChange={setValue}
      placeholder='Search companies'
      emptyText='No results'
    />
  )
}

describe('ComboboxInput', () => {
  test('shows the empty state when the typed search matches no option', async () => {
    const user = userEvent.setup()
    render(<Harness />)

    await user.type(screen.getByRole('combobox'), 'missing')

    expect(await screen.findByText('No results')).toBeInTheDocument()
  })

  test('filters options by label and selects the matched option', async () => {
    const user = userEvent.setup()
    render(<Harness />)

    const input = screen.getByRole('combobox')
    await user.click(input)
    await user.type(input, 'acme')

    const option = await screen.findByRole('option')
    expect(option).toHaveTextContent('Acme Corp')
    await user.click(option)

    expect(input).toHaveValue('Acme Corp')
  })
})
