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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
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
import { ledgerEntryLabelKey } from '@/features/finance/lib/ledger-entry-types'
import { formatQuota } from '@/lib/format'
import { formatDateTimeObject } from '@/lib/time'

import {
  createSalesCustomerCreditRequest,
  getSalesCustomerCredits,
  getSalesCustomerLedger,
  getSalesCustomerMemberConsumption,
} from '../api'

const CREDIT_PAGE_SIZE = 10

const SALES_ENTRY_TYPES = [
  { value: 'manual_credit', labelKey: 'Manual credit' },
  { value: 'manual_debit', labelKey: 'Manual debit' },
  { value: 'compensation', labelKey: 'Compensation' },
] as const

type CreditRequestForm = {
  entryType: string
  amount: string
  externalReference: string
  reason: string
  note: string
}

const EMPTY_FORM: CreditRequestForm = {
  entryType: 'manual_credit',
  amount: '',
  externalReference: '',
  reason: '',
  note: '',
}

// A sales user reads the review state of their own requests, so the label and the
// tone must stay in step with the finance screen.
function creditStatusLabelKey(status: string): string {
  switch (status) {
    case 'approved':
      return 'Approved'
    case 'rejected':
      return 'Rejected'
    case 'pending_escalation':
      return 'Pending escalation'
    default:
      return 'Pending'
  }
}

function creditStatusVariant(status: string) {
  if (status === 'approved') return 'success' as const
  if (status === 'rejected') return 'danger' as const
  return 'warning' as const
}

/**
 * Sales-side credit history plus an adjustment request form.
 *
 * A sales user reconciles "has the customer paid?" from the same ledger finance
 * writes, so the list is read-only here and the form only files a pending
 * request: approval stays with finance, which keeps the maker-checker rule
 * intact while removing the offline phone call that used to be the only way to
 * report a payment.
 */
export function SalesCustomerCredits(props: {
  companyId: number
  customerName: string
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [isRequestOpen, setIsRequestOpen] = useState(false)
  const [form, setForm] = useState<CreditRequestForm>(EMPTY_FORM)
  // The ledger is the primary history: paid credits and administrator quota
  // changes never create a review request, so a request-only list would hide most
  // of the money that actually moved.
  const ledgerQuery = useQuery({
    queryKey: ['business', 'sales', 'customers', props.companyId, 'ledger'],
    queryFn: () => getSalesCustomerLedger(props.companyId, 1, CREDIT_PAGE_SIZE),
    enabled: props.companyId > 0,
  })
  const creditsQuery = useQuery({
    queryKey: ['business', 'sales', 'customers', props.companyId, 'credits'],
    queryFn: () =>
      getSalesCustomerCredits(props.companyId, 1, CREDIT_PAGE_SIZE),
    enabled: props.companyId > 0,
  })
  const requestMutation = useMutation({
    mutationFn: async () => {
      const amount = Number(form.amount)
      if (!Number.isSafeInteger(amount) || amount <= 0) {
        throw new Error(t('Amount must be a positive integer'))
      }
      // The backend rejects a request without these, so validate here instead of
      // surfacing a server error after the user filled in everything else.
      if (!form.externalReference.trim()) {
        throw new Error(t('External reference is required'))
      }
      if (!form.reason.trim()) {
        throw new Error(t('Reason is required'))
      }
      if (!form.note.trim()) {
        throw new Error(t('Note is required'))
      }
      return createSalesCustomerCreditRequest(props.companyId, {
        entry_type: form.entryType,
        amount,
        external_reference: form.externalReference.trim(),
        reason: form.reason.trim(),
        note: form.note.trim(),
      })
    },
    onSuccess: async () => {
      toast.success(t('Adjustment request submitted for finance review'))
      setIsRequestOpen(false)
      setForm(EMPTY_FORM)
      await queryClient.invalidateQueries({
        queryKey: [
          'business',
          'sales',
          'customers',
          props.companyId,
          'credits',
        ],
      })
      await queryClient.invalidateQueries({
        queryKey: ['business', 'sales', 'customers', props.companyId, 'ledger'],
      })
      await queryClient.invalidateQueries({
        queryKey: [
          'business',
          'sales',
          'customers',
          props.companyId,
          'summary',
        ],
      })
    },
    onError: (error) => {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Adjustment request operation failed')
      )
    },
  })
  const items = creditsQuery.data?.items ?? []
  const ledgerItems = ledgerQuery.data?.items ?? []
  const update = (name: keyof CreditRequestForm, value: string) => {
    setForm((previous) => ({ ...previous, [name]: value }))
  }

  return (
    <div>
      <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
        <div>
          <p className='text-sm font-medium'>{t('Balance adjustments')}</p>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Credits and adjustments recorded for this customer. Finance approves every request.'
            )}
          </p>
        </div>
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={() => setIsRequestOpen(true)}
        >
          <Plus className='size-3.5' />
          {t('Request adjustment')}
        </Button>
      </div>
      {ledgerQuery.isLoading && <Skeleton className='h-16 w-full' />}
      {!ledgerQuery.isLoading && ledgerQuery.isError && (
        <p className='text-destructive text-sm'>{t('Failed to load')}</p>
      )}
      {!ledgerQuery.isLoading &&
        !ledgerQuery.isError &&
        ledgerItems.length === 0 &&
        items.length === 0 && (
          <Empty className='min-h-24 border-0'>
            <EmptyHeader>
              <EmptyTitle>{t('No adjustments yet')}</EmptyTitle>
              <EmptyDescription>
                {t('Finance records every credit this customer receives.')}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        )}
      {ledgerItems.length > 0 && (
        <div className='space-y-2'>
          {ledgerItems.map((entry) => (
            <div
              key={entry.id}
              className='grid gap-1 rounded-lg border px-3 py-2 text-sm sm:grid-cols-[1fr_auto_auto]'
            >
              <span className='truncate'>
                {t(ledgerEntryLabelKey(entry.entry_type))} ·{' '}
                {entry.external_reference || t('Adjustment')}
              </span>
              <span
                className={
                  entry.amount < 0 ? 'text-destructive' : 'font-medium'
                }
              >
                {formatQuota(entry.amount)}
              </span>
              <span className='text-muted-foreground text-xs'>
                {formatDateTimeObject(new Date(entry.created_at * 1000))}
              </span>
              {entry.balance_snapshot_available ? (
                <span className='text-muted-foreground text-xs sm:col-span-3'>
                  {t('Balance after')}: {formatQuota(entry.balance_after)}
                </span>
              ) : null}
            </div>
          ))}
        </div>
      )}
      {items.length > 0 && (
        <div className='space-y-2'>
          {items.map((item) => (
            <div
              key={item.id}
              className='grid gap-1 rounded-lg border px-3 py-2 text-sm sm:grid-cols-[1fr_auto_auto]'
            >
              <span className='truncate'>
                {item.reason} · {item.external_reference}
              </span>
              <span className='text-muted-foreground'>
                {formatQuota(item.amount)}
              </span>
              <span className='text-muted-foreground text-xs'>
                {formatDateTimeObject(new Date(item.created_at * 1000))}
              </span>
              <span className='sm:col-span-3'>
                <StatusBadge
                  label={t(creditStatusLabelKey(item.status))}
                  variant={creditStatusVariant(item.status)}
                  copyable={false}
                />
              </span>
            </div>
          ))}
        </div>
      )}
      <Dialog
        open={isRequestOpen}
        onOpenChange={(open) => {
          if (!requestMutation.isPending) {
            setIsRequestOpen(open)
            if (!open) setForm(EMPTY_FORM)
          }
        }}
        title={t('Request balance adjustment')}
        description={t(
          'The request is pending until finance approves it. {{customer}}',
          { customer: props.customerName }
        )}
        footer={
          <>
            <Button
              type='button'
              variant='outline'
              disabled={requestMutation.isPending}
              onClick={() => setIsRequestOpen(false)}
            >
              {t('Cancel')}
            </Button>
            <Button
              type='button'
              disabled={requestMutation.isPending}
              onClick={() => requestMutation.mutate()}
            >
              {requestMutation.isPending ? t('Processing...') : t('Submit')}
            </Button>
          </>
        }
      >
        <div className='grid gap-4 sm:grid-cols-2'>
          <div className='grid gap-2'>
            <Label htmlFor='sales-credit-entry-type'>
              {t('Adjustment type')}
            </Label>
            <Select
              items={SALES_ENTRY_TYPES.map((entry) => ({
                value: entry.value,
                label: t(entry.labelKey),
              }))}
              value={form.entryType}
              onValueChange={(value) => update('entryType', value ?? '')}
            >
              <SelectTrigger id='sales-credit-entry-type'>
                <SelectValue placeholder={t('Select an adjustment type')} />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {SALES_ENTRY_TYPES.map((entry) => (
                    <SelectItem key={entry.value} value={entry.value}>
                      {t(entry.labelKey)}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
          <div className='grid gap-2'>
            <Label htmlFor='sales-credit-amount'>{t('Amount')}</Label>
            <Input
              id='sales-credit-amount'
              inputMode='numeric'
              value={form.amount}
              onChange={(event) => update('amount', event.target.value)}
            />
          </div>
          <div className='grid gap-2 sm:col-span-2'>
            <Label htmlFor='sales-credit-reference'>
              {t('External reference')} *
            </Label>
            <Input
              id='sales-credit-reference'
              required
              value={form.externalReference}
              onChange={(event) =>
                update('externalReference', event.target.value)
              }
            />
          </div>
          <div className='grid gap-2 sm:col-span-2'>
            <Label htmlFor='sales-credit-reason'>{t('Reason')} *</Label>
            <Input
              id='sales-credit-reason'
              required
              value={form.reason}
              onChange={(event) => update('reason', event.target.value)}
            />
          </div>
          <div className='grid gap-2 sm:col-span-2'>
            <Label htmlFor='sales-credit-note'>{t('Note')} *</Label>
            <Textarea
              id='sales-credit-note'
              required
              rows={3}
              value={form.note}
              onChange={(event) => update('note', event.target.value)}
            />
          </div>
        </div>
      </Dialog>
    </div>
  )
}

/**
 * Member-paid usage: what the customer's people spent from their OWN wallets with
 * their own keys. A member cannot bind a personal key to the enterprise project,
 * so this spend never reaches the enterprise balance or the payable amount — the
 * panel says so instead of letting a reader add the two together.
 */
export function SalesMemberConsumption(props: { companyId: number }) {
  const { t } = useTranslation()
  const [days, setDays] = useState(30)
  const query = useQuery({
    queryKey: [
      'business',
      'sales',
      'customers',
      props.companyId,
      'member-consumption',
      days,
    ],
    queryFn: () => getSalesCustomerMemberConsumption(props.companyId, days),
    enabled: props.companyId > 0,
  })
  const summary = query.data

  return (
    <div>
      <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
        <div>
          <p className='text-sm font-medium'>{t('Member usage')}</p>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Paid from each member own wallet. It is not part of the enterprise balance or the payable amount.'
            )}
          </p>
        </div>
        <Select
          items={[
            { value: '7', label: t('Last 7 days') },
            { value: '30', label: t('Last 30 days') },
            { value: '90', label: t('Last 90 days') },
          ]}
          value={String(days)}
          onValueChange={(value) => setDays(Number(value ?? 30) || 30)}
        >
          <SelectTrigger className='w-40'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectGroup>
              <SelectItem value='7'>{t('Last 7 days')}</SelectItem>
              <SelectItem value='30'>{t('Last 30 days')}</SelectItem>
              <SelectItem value='90'>{t('Last 90 days')}</SelectItem>
            </SelectGroup>
          </SelectContent>
        </Select>
      </div>
      {query.isLoading && <Skeleton className='h-16 w-full' />}
      {!query.isLoading && query.isError && (
        <p className='text-destructive text-sm'>{t('Failed to load')}</p>
      )}
      {!query.isLoading &&
        !query.isError &&
        summary &&
        summary.member_count === 0 && (
          <Empty className='min-h-24 border-0'>
            <EmptyHeader>
              <EmptyTitle>{t('No member usage')}</EmptyTitle>
              <EmptyDescription>
                {t(
                  'Members spend from their own wallets; their usage appears here once they call a model.'
                )}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        )}
      {!query.isLoading &&
        !query.isError &&
        summary &&
        summary.member_count > 0 && (
          <div className='space-y-2'>
            <div className='text-muted-foreground flex flex-wrap gap-4 text-xs'>
              <span>
                {t('Total')}: {formatQuota(summary.total_quota)}
              </span>
              <span>
                {t('Calls')}: {summary.total_calls}
              </span>
              <span>
                {t('Members')}: {summary.member_count}
              </span>
            </div>
            {summary.members.map((member) => (
              <div
                key={member.user_id}
                className='flex items-center justify-between rounded-lg border px-3 py-2 text-sm'
              >
                <span className='truncate'>
                  {member.display_name || member.username || member.user_id}
                </span>
                <span className='text-muted-foreground'>
                  {formatQuota(member.quota)} · {member.calls}
                </span>
              </div>
            ))}
          </div>
        )}
    </div>
  )
}
