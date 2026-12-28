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
import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { useDebounce } from '@/hooks/use-debounce'

import { searchCompanyUserCandidates, type CompanyUserCandidate } from '../api'

type CompanyUserPickerProps = {
  selectedUserIds: number[]
  onSelectedUserIdsChange: (userIds: number[]) => void
  /** Enterprise being edited; its own members stay selectable. */
  companyId?: number
  /** The owner account, rendered as checked and locked. */
  ownerUserId?: number
  /** Names already known for selected accounts, so chips survive re-searching. */
  knownLabels?: Record<number, string>
  multiple?: boolean
  label?: string
}

export function CompanyUserPicker(props: CompanyUserPickerProps) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState('')
  const [labels, setLabels] = useState<Record<number, string>>({})
  const debouncedKeyword = useDebounce(keyword, 300)
  const candidatesQuery = useQuery({
    queryKey: ['business', 'user-candidates', debouncedKeyword],
    queryFn: () => searchCompanyUserCandidates(debouncedKeyword),
    staleTime: 30 * 1000,
  })
  const candidates = candidatesQuery.data ?? []
  const selected = useMemo(
    () => new Set(props.selectedUserIds),
    [props.selectedUserIds]
  )

  const labelFor = (userId: number) =>
    labels[userId] ?? props.knownLabels?.[userId] ?? `#${userId}`

  const toggle = (candidate: CompanyUserCandidate, checked: boolean) => {
    setLabels((current) => ({
      ...current,
      [candidate.id]:
        current[candidate.id] || candidate.display_name || candidate.username,
    }))
    if (props.multiple === false) {
      props.onSelectedUserIdsChange(checked ? [candidate.id] : [])
      return
    }
    if (checked) {
      if (selected.has(candidate.id)) return
      props.onSelectedUserIdsChange([...props.selectedUserIds, candidate.id])
      return
    }
    props.onSelectedUserIdsChange(
      props.selectedUserIds.filter((id) => id !== candidate.id)
    )
  }

  return (
    <div className='flex flex-col gap-2'>
      <Label>{props.label ?? t('Users')}</Label>
      <Input
        value={keyword}
        onChange={(event) => setKeyword(event.currentTarget.value)}
        placeholder={t('Search by username, display name, email or user ID')}
      />
      {props.selectedUserIds.length > 0 ? (
        <div className='flex flex-wrap gap-2'>
          {props.selectedUserIds.map((userId) => (
            <span
              key={userId}
              className='bg-secondary text-secondary-foreground inline-flex items-center gap-1 rounded-full px-3 py-1 text-xs'
            >
              {labelFor(userId)}
              {props.ownerUserId === userId ? null : (
                <button
                  type='button'
                  aria-label={t('Remove')}
                  onClick={() =>
                    props.onSelectedUserIdsChange(
                      props.selectedUserIds.filter((id) => id !== userId)
                    )
                  }
                >
                  <X className='size-3' />
                </button>
              )}
            </span>
          ))}
        </div>
      ) : null}
      <div className='max-h-56 overflow-y-auto rounded-md border'>
        {candidatesQuery.isLoading ? (
          <div className='flex justify-center py-6'>
            <Spinner />
          </div>
        ) : null}
        {!candidatesQuery.isLoading && candidates.length === 0 ? (
          <p className='text-muted-foreground px-3 py-6 text-center text-sm'>
            {t('No matching users')}
          </p>
        ) : null}
        {candidates.map((candidate) => (
          <CompanyUserOption
            key={candidate.id}
            candidate={candidate}
            companyId={props.companyId}
            checked={
              props.ownerUserId === candidate.id || selected.has(candidate.id)
            }
            locked={props.ownerUserId === candidate.id}
            onCheckedChange={(checked) => toggle(candidate, checked)}
          />
        ))}
      </div>
    </div>
  )
}

function CompanyUserOption(props: {
  candidate: CompanyUserCandidate
  companyId?: number
  checked: boolean
  locked: boolean
  onCheckedChange: (checked: boolean) => void
}) {
  const { t } = useTranslation()
  const candidate = props.candidate
  const belongsToEditedCompany =
    props.companyId !== undefined && candidate.company_id === props.companyId
  // An account can own or join only one enterprise. A self-registered account
  // owns a data-free placeholder that the server retires automatically, so only a
  // customer with real business data is truly unavailable.
  const adoptablePlaceholder =
    !props.locked && candidate.is_owner && candidate.adoptable_placeholder
  const occupied =
    !props.locked &&
    candidate.company_id > 0 &&
    !belongsToEditedCompany &&
    !adoptablePlaceholder
  const label = candidate.display_name || candidate.username

  let binding = ''
  if (adoptablePlaceholder) {
    binding = t(
      'Owns an empty enterprise profile; joining retires it automatically.'
    )
  } else if (candidate.is_owner) {
    binding = t('Already the owner of {{company}}', {
      company: candidate.company_name,
    })
  } else if (occupied) {
    binding = t('Already belongs to {{company}}', {
      company: candidate.company_name,
    })
  }

  return (
    <label className='flex cursor-pointer items-start gap-2 border-b px-3 py-2 last:border-b-0'>
      <Checkbox
        className='mt-0.5'
        checked={props.checked}
        disabled={props.locked || occupied}
        onCheckedChange={(checked) => props.onCheckedChange(checked)}
      />
      <span className='min-w-0 flex-1'>
        <span className='block truncate text-sm font-medium'>{label}</span>
        <span className='text-muted-foreground block truncate text-xs'>
          #{candidate.id} · {candidate.username}
          {candidate.email ? ` · ${candidate.email}` : ''}
        </span>
        {binding ? (
          <span
            className={
              occupied
                ? 'text-destructive block text-xs'
                : 'text-muted-foreground block text-xs'
            }
          >
            {binding}
          </span>
        ) : null}
      </span>
    </label>
  )
}
