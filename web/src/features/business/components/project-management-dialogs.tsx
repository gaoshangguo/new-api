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
*/
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'

import {
  assignBusinessProjectToken,
  createBusinessProject,
  createBusinessProjectToken,
  getBusinessProjectSummary,
  getBusinessProjectTokenCandidates,
  getBusinessProjectTokens,
  unbindBusinessProjectToken,
  updateBusinessProject,
  type BusinessProjectMutation,
} from '../api'
import type { BusinessProject } from '../types'

// P0-06 项目管理的创建/编辑/令牌绑定/报表弹窗。

export function CreateProjectDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  companyId: number
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  const [budget, setBudget] = useState('0')
  const [lowBalance, setLowBalance] = useState('0')
  const [modelLimits, setModelLimits] = useState('[]')
  const [channelLimits, setChannelLimits] = useState('[]')
  const [saving, setSaving] = useState(false)

  const handleSave = async () => {
    if (!name.trim()) {
      toast.error(t('Project name is required'))
      return
    }
    const payload: BusinessProjectMutation = {
      name: name.trim(),
      budget_quota: Number(budget) || 0,
      low_balance_quota: Number(lowBalance) || 0,
      model_limits: modelLimits.trim() || '[]',
      channel_limits: channelLimits.trim() || '[]',
    }
    setSaving(true)
    try {
      await createBusinessProject(props.companyId, payload)
      toast.success(t('Project created'))
      props.onSaved()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to create project')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Create project')}
      description={t('A project groups API keys with a shared budget and model controls.')}
      footer={
        <div className='flex justify-end gap-2'>
          <Button type='button' variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={handleSave} disabled={saving}>
            {saving ? t('Saving...') : t('Create')}
          </Button>
        </div>
      }
    >
      <div className='flex flex-col gap-4'>
        <div className='flex flex-col gap-1'>
          <Label>{t('Project name')} *</Label>
          <Input value={name} onChange={(e) => setName(e.currentTarget.value)} />
        </div>
        <div className='grid grid-cols-2 gap-3'>
          <div className='flex flex-col gap-1'>
            <Label>{t('Project budget')}</Label>
            <Input
              type='number'
              value={budget}
              onChange={(e) => setBudget(e.currentTarget.value)}
            />
          </div>
          <div className='flex flex-col gap-1'>
            <Label>{t('Low balance threshold')}</Label>
            <Input
              type='number'
              value={lowBalance}
              onChange={(e) => setLowBalance(e.currentTarget.value)}
            />
          </div>
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Model limits')}</Label>
          <Textarea
            value={modelLimits}
            onChange={(e) => setModelLimits(e.currentTarget.value)}
            rows={2}
            className='font-mono text-xs'
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Channel limits')}</Label>
          <Textarea
            value={channelLimits}
            onChange={(e) => setChannelLimits(e.currentTarget.value)}
            rows={2}
            className='font-mono text-xs'
          />
        </div>
      </div>
    </Dialog>
  )
}

export function EditProjectDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  project: BusinessProject
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState(props.project.name)
  const [budget, setBudget] = useState(String(props.project.budget_quota))
  const [lowBalance, setLowBalance] = useState(String(props.project.low_balance_quota))
  const [modelLimits, setModelLimits] = useState(props.project.model_limits || '[]')
  const [channelLimits, setChannelLimits] = useState(props.project.channel_limits || '[]')
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const handleSave = async () => {
    if (!name.trim()) {
      toast.error(t('Project name is required'))
      return
    }
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    setSaving(true)
    try {
      await updateBusinessProject(props.project.id, {
        name: name.trim(),
        budget_quota: Number(budget) || 0,
        low_balance_quota: Number(lowBalance) || 0,
        model_limits: modelLimits.trim() || '[]',
        channel_limits: channelLimits.trim() || '[]',
        reason: reason.trim(),
      })
      toast.success(t('Project updated'))
      props.onSaved()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to update project')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Edit project')}
      footer={
        <div className='flex justify-end gap-2'>
          <Button type='button' variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={handleSave} disabled={saving}>
            {saving ? t('Saving...') : t('Save')}
          </Button>
        </div>
      }
    >
      <div className='flex flex-col gap-4'>
        <div className='flex flex-col gap-1'>
          <Label>{t('Project name')} *</Label>
          <Input value={name} onChange={(e) => setName(e.currentTarget.value)} />
        </div>
        <div className='grid grid-cols-2 gap-3'>
          <div className='flex flex-col gap-1'>
            <Label>{t('Project budget')}</Label>
            <Input
              type='number'
              value={budget}
              onChange={(e) => setBudget(e.currentTarget.value)}
            />
          </div>
          <div className='flex flex-col gap-1'>
            <Label>{t('Low balance threshold')}</Label>
            <Input
              type='number'
              value={lowBalance}
              onChange={(e) => setLowBalance(e.currentTarget.value)}
            />
          </div>
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Model limits')}</Label>
          <Textarea
            value={modelLimits}
            onChange={(e) => setModelLimits(e.currentTarget.value)}
            rows={2}
            className='font-mono text-xs'
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Channel limits')}</Label>
          <Textarea
            value={channelLimits}
            onChange={(e) => setChannelLimits(e.currentTarget.value)}
            rows={2}
            className='font-mono text-xs'
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Reason')} *</Label>
          <Textarea
            value={reason}
            onChange={(e) => setReason(e.currentTarget.value)}
            rows={2}
            placeholder={t('Reason for change')}
          />
        </div>
      </div>
    </Dialog>
  )
}
export function BindTokenDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: number
  budgetQuota: number
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [mode, setMode] = useState<'bind' | 'create'>('create')
  const [candidateId, setCandidateId] = useState('')
  const [reason, setReason] = useState('')
  const [newName, setNewName] = useState('')
  // A manager provisioned an unlimited key on the customer's wallet needs a
  // project budget cap, so the copy mirrors what the backend will accept.
  const [newQuota, setNewQuota] = useState('')
  const budgetCapped = props.budgetQuota > 0
  const [saving, setSaving] = useState(false)

  const tokensQuery = useQuery({
    queryKey: ['business', 'project-tokens', props.projectId],
    queryFn: () => getBusinessProjectTokens(props.projectId),
    enabled: props.open && props.projectId > 0,
  })
  const candidatesQuery = useQuery({
    queryKey: ['business', 'project-token-candidates', props.projectId],
    queryFn: () => getBusinessProjectTokenCandidates(props.projectId),
    enabled: props.open && props.projectId > 0 && mode === 'bind',
  })
  const boundTokens = tokensQuery.data ?? []
  const candidates = (candidatesQuery.data ?? []).filter(
    (candidate) => candidate.project_id === 0
  )

  const invalidate = () => {
    void queryClient.invalidateQueries({
      queryKey: ['business', 'project-tokens', props.projectId],
    })
    void queryClient.invalidateQueries({
      queryKey: ['business', 'project-token-candidates', props.projectId],
    })
    props.onSaved()
  }

  const handleCreate = async () => {
    if (!newName.trim()) {
      toast.error(t('Key name is required'))
      return
    }
    const quota = Number(newQuota)
    if (!Number.isInteger(quota) || quota < 0) {
      toast.error(t('Quota must be zero or greater'))
      return
    }
    if (quota === 0 && !budgetCapped) {
      toast.error(
        t(
          'This project has no budget cap, so a positive key quota is required.'
        )
      )
      return
    }
    setSaving(true)
    try {
      await createBusinessProjectToken(props.projectId, {
        name: newName.trim(),
        unlimited_quota: quota === 0,
        remain_quota: quota,
      })
      toast.success(t('Project key created'))
      setNewName('')
      invalidate()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to create project key')
      )
    } finally {
      setSaving(false)
    }
  }

  const handleBind = async () => {
    const id = Number(candidateId)
    if (!Number.isInteger(id) || id <= 0) {
      toast.error(t('Select an API key to bind'))
      return
    }
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    setSaving(true)
    try {
      await assignBusinessProjectToken(props.projectId, id, reason.trim())
      toast.success(t('Token bound to project'))
      setCandidateId('')
      setReason('')
      invalidate()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to bind token')
      )
    } finally {
      setSaving(false)
    }
  }

  const handleUnbind = async (tokenId: number) => {
    const unbindReason = reason.trim()
    if (!unbindReason) {
      toast.error(t('Reason is required'))
      return
    }
    setSaving(true)
    try {
      await unbindBusinessProjectToken(props.projectId, tokenId, unbindReason)
      toast.success(t('Token unbound from project'))
      invalidate()
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to unbind token')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Project API keys')}
      description={t(
        'Keys created or bound here are owned by the project owner account.'
      )}
      footer={
        <div className='flex justify-end gap-2'>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
          >
            {t('Close')}
          </Button>
          {mode === 'create' ? (
            <Button type='button' onClick={handleCreate} disabled={saving}>
              {saving ? t('Saving...') : t('Create and bind')}
            </Button>
          ) : (
            <Button type='button' onClick={handleBind} disabled={saving}>
              {saving ? t('Saving...') : t('Bind')}
            </Button>
          )}
        </div>
      }
    >
      <div className='flex flex-col gap-4'>
        <div className='flex gap-2'>
          <Button
            type='button'
            size='sm'
            variant={mode === 'create' ? 'default' : 'outline'}
            onClick={() => setMode('create')}
          >
            {t('Create a new key')}
          </Button>
          <Button
            type='button'
            size='sm'
            variant={mode === 'bind' ? 'default' : 'outline'}
            onClick={() => setMode('bind')}
          >
            {t('Bind an existing key')}
          </Button>
        </div>

        {mode === 'create' ? (
          <div className='flex flex-col gap-3'>
            <div className='flex flex-col gap-1'>
              <Label>{t('Key name')} *</Label>
              <Input
                value={newName}
                onChange={(e) => setNewName(e.currentTarget.value)}
                placeholder={t('Enter a name')}
              />
            </div>
            <div className='flex flex-col gap-1'>
              <Label>{t('Key quota')}</Label>
              <Input
                type='number'
                value={newQuota}
                onChange={(e) => setNewQuota(e.currentTarget.value)}
                placeholder={budgetCapped ? t('0') : t('Required')}
              />
              <p className='text-muted-foreground text-xs'>
                {budgetCapped
                  ? t(
                      '0 means unlimited, which requires the project to have a budget cap.'
                    )
                  : t(
                      'This project has no budget cap, so a positive key quota is required.'
                    )}
              </p>
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'The owner can read the full key from their own key list after creation.'
              )}
            </p>
          </div>
        ) : (
          <>
            <div className='flex flex-col gap-1'>
              <Label>{t('API key')}</Label>
              {candidatesQuery.isLoading ? (
                <Skeleton className='h-9 w-full' />
              ) : candidates.length === 0 ? (
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'No unbound keys are available for the project owner. Create one instead.'
                  )}
                </p>
              ) : (
                <Select
                  items={candidates.map((candidate) => ({
                    value: String(candidate.id),
                    label: `#${candidate.id} · ${candidate.name} · ${candidate.key}`,
                  }))}
                  value={candidateId || null}
                  onValueChange={(value) => {
                    if (value) setCandidateId(String(value))
                  }}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder={t('Select an API key')} />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {candidates.map((candidate) => (
                        <SelectItem
                          key={candidate.id}
                          value={String(candidate.id)}
                        >
                          {`#${candidate.id} · ${candidate.name} · ${candidate.key}`}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              )}
            </div>
            <div className='flex flex-col gap-1'>
              <Label>{t('Reason')} *</Label>
              <Textarea
                value={reason}
                onChange={(e) => setReason(e.currentTarget.value)}
                rows={2}
                placeholder={t('Reason for binding')}
              />
            </div>
          </>
        )}

        <div className='flex flex-col gap-1'>
          <Label>{t('Bound keys')}</Label>
          {boundTokens.length === 0 ? (
            <p className='text-muted-foreground text-sm'>
              {t('No keys are bound to this project yet.')}
            </p>
          ) : (
            <ul className='flex flex-col gap-2'>
              {boundTokens.map((token) => (
                <li
                  key={token.id}
                  className='flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm'
                >
                  <span className='truncate'>
                    #{token.id} · {token.name}
                  </span>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={saving}
                    onClick={() => void handleUnbind(token.id)}
                  >
                    {t('Unbind')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {boundTokens.length > 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t(
                'Unbinding requires the reason field above. Historical usage stays attributed to this project.'
              )}
            </p>
          ) : null}
        </div>
      </div>
    </Dialog>
  )
}

export function ProjectReportDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: number
}) {
  const { t } = useTranslation()
  const { data } = useQuery({
    queryKey: ['project-summary', props.projectId],
    queryFn: () => getBusinessProjectSummary(props.projectId),
    enabled: props.open && props.projectId > 0,
  })

  const items = data
    ? [
        { label: t('Balance'), value: String(data.balance) },
        { label: t('API keys'), value: String(data.token_count) },
        { label: t('Consumed'), value: String(data.consumed_quota) },
        { label: t('Requests'), value: String(data.request_count) },
        { label: t('Errors'), value: String(data.error_count) },
      ]
    : []

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Project report')}
      description={t('Usage and balance summary for this project.')}
    >
      <div className='flex flex-col gap-3'>
        {data ? (
          <div className='grid grid-cols-2 gap-3'>
            {items.map((item) => (
              <div key={item.label} className='rounded-lg border bg-muted/40 p-3'>
                <p className='text-muted-foreground text-xs'>{item.label}</p>
                <p className='mt-1 font-semibold'>{item.value}</p>
              </div>
            ))}
          </div>
        ) : null}
        {data?.alerts && data.alerts.length > 0 ? (
          <div className='flex flex-col gap-2'>
            <Label>{t('Alerts')}</Label>
            {data.alerts.map((alert) => (
              <p key={alert} className='text-sm text-destructive'>
                {alert}
              </p>
            ))}
          </div>
        ) : null}
      </div>
    </Dialog>
  )
}