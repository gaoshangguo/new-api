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
import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { getChannels, getEnabledModels } from '@/features/channels/api'

import {
  formatChannelLimits,
  formatModelLimits,
  parseChannelLimits,
  parseModelLimits,
} from '../lib/project-limits'

type LimitPickerProps = {
  label: string
  description: string
  placeholder: string
  emptyHint: string
  values: string[]
  options: string[]
  loading?: boolean
  allowFreeText?: boolean
  /** Renders an option token for display; selection still uses the raw token. */
  renderOption?: (token: string) => string
  onValuesChange: (values: string[]) => void
}

function LimitPicker(props: LimitPickerProps) {
  const { t } = useTranslation()
  const listId = useId()
  const [keyword, setKeyword] = useState('')
  const selected = useMemo(() => new Set(props.values), [props.values])
  const labelFor = (token: string) => props.renderOption?.(token) ?? token

  const suggestions = useMemo(() => {
    const term = keyword.trim().toLowerCase()
    return props.options
      .filter((option) => !selected.has(option))
      .filter((option) => {
        if (!term) return true
        // Match the raw token and its rendered label so operators can search by
        // either the ID or the human-readable name.
        return (
          option.toLowerCase().includes(term) ||
          labelFor(option).toLowerCase().includes(term)
        )
      })
      .slice(0, 50)
    // labelFor is derived from renderOption, which is stable per render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [keyword, props.options, selected, props.renderOption])

  const add = (value: string) => {
    const next = value.trim()
    if (!next || selected.has(next)) return
    props.onValuesChange([...props.values, next])
    setKeyword('')
  }

  const remove = (value: string) => {
    props.onValuesChange(props.values.filter((item) => item !== value))
  }

  const canAddFreeText =
    props.allowFreeText &&
    keyword.trim() !== '' &&
    !selected.has(keyword.trim()) &&
    suggestions.length === 0

  return (
    <div className='flex flex-col gap-1.5'>
      <Label htmlFor={listId}>{props.label}</Label>
      {props.values.length > 0 ? (
        <div className='flex flex-wrap gap-1.5'>
          {props.values.map((value) => (
            <Badge key={value} variant='secondary' className='gap-1'>
              <span className='max-w-56 truncate'>{labelFor(value)}</span>
              <button
                type='button'
                aria-label={t('Remove {{name}}', { name: labelFor(value) })}
                onClick={() => remove(value)}
                className='text-muted-foreground hover:text-foreground'
              >
                <X className='size-3' />
              </button>
            </Badge>
          ))}
        </div>
      ) : (
        <p className='text-muted-foreground text-xs'>{props.emptyHint}</p>
      )}
      <Input
        id={listId}
        value={keyword}
        placeholder={props.placeholder}
        onChange={(event) => setKeyword(event.currentTarget.value)}
        onKeyDown={(event) => {
          if (event.key !== 'Enter') return
          event.preventDefault()
          if (suggestions.length > 0) {
            add(suggestions[0])
            return
          }
          if (canAddFreeText) add(keyword)
        }}
      />
      {props.loading ? (
        <div className='flex items-center gap-2 text-xs'>
          <Spinner className='size-3' />
          <span className='text-muted-foreground'>{t('Loading...')}</span>
        </div>
      ) : null}
      {suggestions.length > 0 ? (
        <div className='max-h-40 overflow-y-auto rounded-md border'>
          {suggestions.map((option) => (
            <button
              key={option}
              type='button'
              onClick={() => add(option)}
              className='hover:bg-muted block w-full truncate px-2 py-1.5 text-left text-xs'
            >
              {labelFor(option)}
            </button>
          ))}
        </div>
      ) : null}
      {canAddFreeText ? (
        <button
          type='button'
          onClick={() => add(keyword)}
          className='text-primary self-start text-xs hover:underline'
        >
          {t('Add "{{name}}"', { name: keyword.trim() })}
        </button>
      ) : null}
    </div>
  )
}

/**
 * Model allow-list editor for a business project. An empty list means "no
 * restriction"; a non-empty list is an explicit allow-list enforced at runtime.
 */
export function ProjectModelLimitsField(props: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const modelsQuery = useQuery({
    queryKey: ['business', 'enabled-models'],
    queryFn: getEnabledModels,
    staleTime: 5 * 60 * 1000,
  })
  const models = modelsQuery.data?.data ?? []

  return (
    <LimitPicker
      label={t('Model limits')}
      description={t('Only the selected models may be called by keys in this project.')}
      placeholder={t('Search models')}
      emptyHint={t('Leave empty to allow every model.')}
      values={parseModelLimits(props.value)}
      options={models}
      loading={modelsQuery.isLoading}
      allowFreeText
      onValuesChange={(values) => props.onChange(formatModelLimits(values))}
    />
  )
}

/**
 * Channel allow-list editor for a business project. Channel IDs come from the
 * channel console; an empty list means every channel is allowed.
 */
export function ProjectChannelLimitsField(props: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const channelsQuery = useQuery({
    queryKey: ['business', 'channel-options'],
    queryFn: () => getChannels({ p: 1, page_size: 200 }),
    staleTime: 5 * 60 * 1000,
  })
  const channelLabels = useMemo(() => {
    const items = channelsQuery.data?.data?.items ?? []
    const labels: Record<string, string> = {}
    for (const channel of items) labels[`${channel.id}`] = channel.name
    return labels
  }, [channelsQuery.data])
  const selectedIds = parseChannelLimits(props.value)

  // The picker works on opaque string tokens. Channel IDs are used directly so
  // selection, de-duplication and removal never depend on display labels.
  return (
    <LimitPicker
      label={t('Channel limits')}
      description={t('Only the selected channels may serve keys in this project.')}
      placeholder={t('Search channels by ID')}
      emptyHint={t('Leave empty to allow every channel.')}
      values={selectedIds.map((id) => `${id}`)}
      options={(channelsQuery.data?.data?.items ?? []).map(
        (channel) => `${channel.id}`
      )}
      renderOption={(token) => {
        const name = channelLabels[token]
        return name ? `${token} · ${name}` : token
      }}
      loading={channelsQuery.isLoading}
      onValuesChange={(values) => {
        const ids = values
          .map((value) => Number(value))
          .filter((id) => Number.isInteger(id) && id > 0)
        props.onChange(formatChannelLimits(ids))
      }}
    />
  )
}
