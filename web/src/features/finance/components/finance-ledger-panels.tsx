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
import { ChevronLeft, ChevronRight, RotateCcw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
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
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { formatQuota } from '@/lib/format'
import { formatDateTimeObject } from '@/lib/time'

import {
  getBalanceLedgers,
  getBusinessConsumptions,
  getManualCreditRequestPage,
  getProjectBudgetReconciliations,
  initializeOpeningBalance,
  resolveProjectBudgetReconciliation,
  reverseBalanceLedger,
  type BalanceLedgerExportFilters,
  type ManualCreditFilters,
  type ProjectBudgetReconciliation,
} from '../api'
import {
  LEDGER_ENTRY_TYPES,
  ledgerEntryLabelKey,
} from '../lib/ledger-entry-types'
import {
  FINANCE_MANUAL_CREDIT_QUERY_KEY,
  type BalanceLedger,
  type ConsumptionRecord,
  type ManualAdjustmentEntryType,
  type ManualCreditRequest,
} from '../types'

const PAGE_SIZE = 20
const ALL = '__all__'

const ADJUSTMENT_STATUSES = [
  { value: 'pending', labelKey: 'Pending' },
  { value: 'pending_escalation', labelKey: 'Pending escalation' },
  { value: 'approved', labelKey: 'Approved' },
  { value: 'rejected', labelKey: 'Rejected' },
] as const

// One status vocabulary is shared by the filter and the table, so a status the
// backend adds renders as its raw value instead of an empty cell.
function adjustmentStatusLabelKey(status: string): string {
  return (
    ADJUSTMENT_STATUSES.find((item) => item.value === status)?.labelKey ??
    status
  )
}

function adjustmentStatusVariant(status: string) {
  if (status === 'approved') return 'success' as const
  if (status === 'rejected') return 'danger' as const
  return 'warning' as const
}

type FinanceFilterState = {
  companyId: string
  userId: string
  projectId: string
  entryType: string
  status: string
  startAt: string
  endAt: string
}

const EMPTY_FILTER: FinanceFilterState = {
  companyId: '',
  userId: '',
  projectId: '',
  entryType: '',
  status: '',
  startAt: '',
  endAt: '',
}

function positiveInt(value: string): number | undefined {
  const parsed = Number(value)
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : undefined
}

function unixSeconds(value: string): number | undefined {
  if (!value) return undefined
  const timestamp = new Date(value).getTime()
  return Number.isFinite(timestamp) ? Math.floor(timestamp / 1000) : undefined
}

function FinanceFilters(props: {
  value: FinanceFilterState
  onChange: (value: FinanceFilterState) => void
  showStatus?: boolean
  showEntryType?: boolean
}) {
  const { t } = useTranslation()
  const update = (name: keyof FinanceFilterState, next: string) => {
    props.onChange({ ...props.value, [name]: next })
  }
  return (
    <div className='bg-card grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-4'>
      <div className='grid gap-1.5'>
        <Label htmlFor='finance-filter-company'>{t('Enterprise ID')}</Label>
        <Input
          id='finance-filter-company'
          inputMode='numeric'
          value={props.value.companyId}
          onChange={(event) => update('companyId', event.target.value)}
        />
      </div>
      <div className='grid gap-1.5'>
        <Label htmlFor='finance-filter-user'>{t('Customer user ID')}</Label>
        <Input
          id='finance-filter-user'
          inputMode='numeric'
          value={props.value.userId}
          onChange={(event) => update('userId', event.target.value)}
        />
      </div>
      <div className='grid gap-1.5'>
        <Label htmlFor='finance-filter-project'>{t('Project ID')}</Label>
        <Input
          id='finance-filter-project'
          inputMode='numeric'
          value={props.value.projectId}
          onChange={(event) => update('projectId', event.target.value)}
        />
      </div>
      {props.showStatus ? (
        <div className='grid gap-1.5'>
          <Label htmlFor='finance-filter-status'>{t('Status')}</Label>
          <Select
            items={[
              { value: ALL, label: t('All') },
              ...ADJUSTMENT_STATUSES.map((status) => ({
                value: status.value,
                label: t(status.labelKey),
              })),
            ]}
            value={props.value.status || ALL}
            onValueChange={(value) =>
              update('status', value === ALL ? '' : (value ?? ''))
            }
          >
            <SelectTrigger id='finance-filter-status'>
              <SelectValue placeholder={t('All')} />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value={ALL}>{t('All')}</SelectItem>
                {ADJUSTMENT_STATUSES.map((status) => (
                  <SelectItem key={status.value} value={status.value}>
                    {t(status.labelKey)}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
      ) : null}
      {props.showEntryType ? (
        <div className='grid gap-1.5'>
          <Label htmlFor='finance-filter-entry-type'>{t('Entry type')}</Label>
          <Select
            items={[
              { value: ALL, label: t('All') },
              ...LEDGER_ENTRY_TYPES.map((entry) => ({
                value: entry.value,
                label: t(entry.labelKey),
              })),
            ]}
            value={props.value.entryType || ALL}
            onValueChange={(value) =>
              update('entryType', value === ALL ? '' : (value ?? ''))
            }
          >
            <SelectTrigger id='finance-filter-entry-type'>
              <SelectValue placeholder={t('All')} />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value={ALL}>{t('All')}</SelectItem>
                {LEDGER_ENTRY_TYPES.map((entry) => (
                  <SelectItem key={entry.value} value={entry.value}>
                    {t(entry.labelKey)}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
      ) : null}
      <div className='grid gap-1.5'>
        <Label htmlFor='finance-filter-start'>{t('Start time')}</Label>
        <Input
          id='finance-filter-start'
          type='datetime-local'
          value={props.value.startAt}
          onChange={(event) => update('startAt', event.target.value)}
        />
      </div>
      <div className='grid gap-1.5'>
        <Label htmlFor='finance-filter-end'>{t('End time')}</Label>
        <Input
          id='finance-filter-end'
          type='datetime-local'
          value={props.value.endAt}
          onChange={(event) => update('endAt', event.target.value)}
        />
      </div>
    </div>
  )
}

function FinancePagination(props: {
  page: number
  total: number
  busy: boolean
  onPageChange: (page: number) => void
}) {
  const { t } = useTranslation()
  const pageCount = Math.max(1, Math.ceil(props.total / PAGE_SIZE))
  if (props.total <= PAGE_SIZE) return null
  return (
    <div className='flex items-center justify-end gap-2 pt-2'>
      <span className='text-muted-foreground text-xs'>
        {t('Page {{current}} of {{total}}', {
          current: props.page,
          total: pageCount,
        })}
      </span>
      <Button
        size='sm'
        variant='outline'
        aria-label={t('Previous page')}
        disabled={props.busy || props.page <= 1}
        onClick={() => props.onPageChange(props.page - 1)}
      >
        <ChevronLeft className='size-4' />
      </Button>
      <Button
        size='sm'
        variant='outline'
        aria-label={t('Next page')}
        disabled={props.busy || props.page >= pageCount}
        onClick={() => props.onPageChange(props.page + 1)}
      >
        <ChevronRight className='size-4' />
      </Button>
    </div>
  )
}

function toLedgerFilters(
  filter: FinanceFilterState
): BalanceLedgerExportFilters {
  return {
    company_id: positiveInt(filter.companyId),
    user_id: positiveInt(filter.userId),
    project_id: positiveInt(filter.projectId),
    entry_type: filter.entryType || undefined,
    start_at: unixSeconds(filter.startAt),
    end_at: unixSeconds(filter.endAt),
  }
}

// Reference labels keep the audit trail readable: a row without an external
// reference otherwise renders a raw backend identifier such as
// "manual_credit_request" in the middle of translated UI.
const LEDGER_REFERENCE_LABELS: Record<string, string> = {
  manual_credit_request: 'Manual adjustment',
  // Administrator user-management change: immediate, no review, referenced by its
  // audit event instead of a ManualCreditRequest row.
  admin_quota_adjustment: 'Administrator adjustment',
  topup: 'Top-up',
  redemption: 'Redemption code',
  opening_balance: 'Opening balance',
  business_consumption: 'Usage',
}

function ledgerReferenceLabel(referenceType: string): string {
  return LEDGER_REFERENCE_LABELS[referenceType] ?? referenceType
}

/**
 * Adjustment history. The pending queue only shows what still needs a decision,
 * so an accountant had no way to reconcile an approved or rejected adjustment
 * afterwards: the rows existed in the database but no screen listed them.
 */
export function FinanceAdjustmentHistory() {
  const { t } = useTranslation()
  const [filter, setFilter] = useState<FinanceFilterState>(EMPTY_FILTER)
  const [page, setPage] = useState(1)
  const query = useQuery({
    queryKey: ['finance', 'manual-credits', 'history', filter, page],
    queryFn: () => {
      const params: ManualCreditFilters = {
        company_id: positiveInt(filter.companyId),
        user_id: positiveInt(filter.userId),
        project_id: positiveInt(filter.projectId),
        status: filter.status || undefined,
        entry_type: filter.entryType || undefined,
        start_at: unixSeconds(filter.startAt),
        end_at: unixSeconds(filter.endAt),
      }
      return getManualCreditRequestPage(params, page, PAGE_SIZE)
    },
  })
  const items = query.data?.items ?? []
  const entryTypeLabels: Record<ManualAdjustmentEntryType, string> = {
    manual_credit: t('Manual credit'),
    manual_debit: t('Manual debit'),
    compensation: t('Compensation'),
    freeze: t('Freeze balance'),
    unfreeze: t('Unfreeze balance'),
  }

  return (
    <div className='space-y-3'>
      <FinanceFilters
        value={filter}
        onChange={(next) => {
          setFilter(next)
          setPage(1)
        }}
        showStatus
        showEntryType
      />
      {query.isLoading && <Skeleton className='h-40 w-full' />}
      {!query.isLoading && query.isError && (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void query.refetch()}
        />
      )}
      {!query.isLoading && !query.isError && items.length === 0 && (
        <Empty className='min-h-40 border-0'>
          <EmptyHeader>
            <EmptyTitle>{t('No adjustment history')}</EmptyTitle>
            <EmptyDescription>
              {t('Adjustments appear here once finance records them.')}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {!query.isLoading && !query.isError && items.length > 0 && (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Request ID')}</TableHead>
                <TableHead>{t('Adjustment type')}</TableHead>
                <TableHead>{t('Enterprise ID')}</TableHead>
                <TableHead>{t('Customer user ID')}</TableHead>
                <TableHead>{t('Amount')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead>{t('External reference')}</TableHead>
                <TableHead>{t('Created At')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((request: ManualCreditRequest) => (
                <TableRow key={request.id}>
                  <TableCell>{request.id}</TableCell>
                  <TableCell>
                    {entryTypeLabels[request.entry_type] ?? request.entry_type}
                  </TableCell>
                  <TableCell>{request.company_id || '-'}</TableCell>
                  <TableCell>{request.user_id}</TableCell>
                  <TableCell className='font-medium'>
                    {formatQuota(request.amount)}
                  </TableCell>
                  <TableCell>
                    <StatusBadge
                      label={t(adjustmentStatusLabelKey(request.status))}
                      variant={adjustmentStatusVariant(request.status)}
                      copyable={false}
                    />
                  </TableCell>
                  <TableCell className='max-w-44 truncate'>
                    {request.external_reference}
                  </TableCell>
                  <TableCell>
                    {formatDateTimeObject(new Date(request.created_at * 1000))}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <FinancePagination
            page={page}
            total={query.data?.total ?? 0}
            busy={query.isFetching}
            onPageChange={setPage}
          />
        </>
      )}
    </div>
  )
}

export function FinanceLedgerTable(props: { canReverse: boolean }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [filter, setFilter] = useState<FinanceFilterState>(EMPTY_FILTER)
  const [page, setPage] = useState(1)
  const [reversalTarget, setReversalTarget] = useState<BalanceLedger | null>(
    null
  )
  const [reversalReason, setReversalReason] = useState('')
  const query = useQuery({
    queryKey: ['finance', 'ledger', filter, page],
    queryFn: () => getBalanceLedgers(toLedgerFilters(filter), page, PAGE_SIZE),
  })
  const reversalMutation = useMutation({
    mutationFn: async (input: { ledgerId: number; reason: string }) => {
      const response = await reverseBalanceLedger(input.ledgerId, input.reason)
      if (!response.success) {
        throw new Error(response.message || t('Reversal request failed'))
      }
    },
    onSuccess: async () => {
      toast.success(t('Reversal request created'))
      setReversalTarget(null)
      setReversalReason('')
      await queryClient.invalidateQueries({
        queryKey: FINANCE_MANUAL_CREDIT_QUERY_KEY,
      })
      await queryClient.invalidateQueries({ queryKey: ['finance', 'ledger'] })
    },
    onError: (error) => {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Reversal request failed')
      )
    },
  })
  const items = query.data?.items ?? []

  return (
    <div className='space-y-3'>
      <FinanceFilters
        value={filter}
        onChange={(next) => {
          setFilter(next)
          setPage(1)
        }}
        showEntryType
      />
      {query.isLoading && <Skeleton className='h-40 w-full' />}
      {!query.isLoading && query.isError && (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void query.refetch()}
        />
      )}
      {!query.isLoading && !query.isError && items.length === 0 && (
        <Empty className='min-h-40 border-0'>
          <EmptyHeader>
            <EmptyTitle>{t('No ledger entries')}</EmptyTitle>
            <EmptyDescription>
              {t(
                'Credits, adjustments and project usage are recorded here. Clear the filters to see every entry.'
              )}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {!query.isLoading && !query.isError && items.length > 0 && (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Time')}</TableHead>
                <TableHead>{t('Entry type')}</TableHead>
                <TableHead>{t('Enterprise ID')}</TableHead>
                <TableHead>{t('Customer user ID')}</TableHead>
                <TableHead>{t('Project ID')}</TableHead>
                <TableHead>{t('Amount')}</TableHead>
                <TableHead>{t('Usage')}</TableHead>
                <TableHead>{t('Balance')}</TableHead>
                <TableHead>{t('Reference')}</TableHead>
                {props.canReverse ? (
                  <TableHead className='text-right'>{t('Actions')}</TableHead>
                ) : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((entry) => (
                <TableRow key={entry.id}>
                  <TableCell>
                    {formatDateTimeObject(new Date(entry.created_at * 1000))}
                  </TableCell>
                  <TableCell>
                    {t(ledgerEntryLabelKey(entry.entry_type))}
                  </TableCell>
                  <TableCell>{entry.company_id || '-'}</TableCell>
                  <TableCell>{entry.user_id}</TableCell>
                  <TableCell>{entry.project_id || '-'}</TableCell>
                  <TableCell>
                    {entry.amount === 0 ? '-' : formatQuota(entry.amount)}
                  </TableCell>
                  <TableCell>
                    {entry.usage_quota === 0
                      ? '-'
                      : formatQuota(entry.usage_quota)}
                  </TableCell>
                  <TableCell>
                    {entry.balance_snapshot_available
                      ? formatQuota(entry.balance_after)
                      : '-'}
                  </TableCell>
                  <TableCell className='text-muted-foreground max-w-48 truncate text-xs'>
                    {entry.external_reference ||
                      t(ledgerReferenceLabel(entry.reference_type))}
                  </TableCell>
                  {props.canReverse ? (
                    <TableCell className='text-right'>
                      {/* A consumption association belongs to a request and has no
                          wallet delta, so only money entries can be reversed. */}
                      {entry.amount !== 0 ? (
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => setReversalTarget(entry)}
                        >
                          <RotateCcw className='size-3.5' />
                          {t('Reverse')}
                        </Button>
                      ) : null}
                    </TableCell>
                  ) : null}
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <FinancePagination
            page={page}
            total={query.data?.total ?? 0}
            busy={query.isFetching}
            onPageChange={setPage}
          />
        </>
      )}
      <Dialog
        open={reversalTarget !== null}
        onOpenChange={(open) => {
          if (!open && !reversalMutation.isPending) {
            setReversalTarget(null)
            setReversalReason('')
          }
        }}
        title={t('Reverse ledger entry')}
        description={t(
          'Reversals are reviewed by a second user before they touch the balance.'
        )}
        footer={
          <>
            <Button
              type='button'
              variant='outline'
              disabled={reversalMutation.isPending}
              onClick={() => {
                setReversalTarget(null)
                setReversalReason('')
              }}
            >
              {t('Cancel')}
            </Button>
            <Button
              type='button'
              disabled={reversalMutation.isPending || !reversalReason.trim()}
              onClick={() => {
                if (!reversalTarget) return
                reversalMutation.mutate({
                  ledgerId: reversalTarget.id,
                  reason: reversalReason.trim(),
                })
              }}
            >
              {reversalMutation.isPending
                ? t('Processing...')
                : t('Create reversal request')}
            </Button>
          </>
        }
      >
        <div className='grid gap-2'>
          <Label htmlFor='ledger-reversal-reason'>{t('Reason')}</Label>
          <Input
            id='ledger-reversal-reason'
            autoFocus
            value={reversalReason}
            disabled={reversalMutation.isPending}
            onChange={(event) => setReversalReason(event.target.value)}
          />
        </div>
      </Dialog>
    </div>
  )
}

export function FinanceConsumptionTable() {
  const { t } = useTranslation()
  const [filter, setFilter] = useState<FinanceFilterState>(EMPTY_FILTER)
  const [page, setPage] = useState(1)
  const query = useQuery({
    queryKey: ['finance', 'consumption', filter, page],
    queryFn: () =>
      getBusinessConsumptions(toLedgerFilters(filter), page, PAGE_SIZE),
  })
  const items = query.data?.items ?? []

  return (
    <div className='space-y-3'>
      <FinanceFilters
        value={filter}
        onChange={(next) => {
          setFilter(next)
          setPage(1)
        }}
      />
      {query.isLoading && <Skeleton className='h-40 w-full' />}
      {!query.isLoading && query.isError && (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void query.refetch()}
        />
      )}
      {!query.isLoading && !query.isError && items.length === 0 && (
        <Empty className='min-h-40 border-0'>
          <EmptyHeader>
            <EmptyTitle>{t('No consumption records')}</EmptyTitle>
            <EmptyDescription>
              {t(
                'Usage is recorded per request for API keys bound to a project.'
              )}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {!query.isLoading && !query.isError && items.length > 0 && (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Time')}</TableHead>
                <TableHead>{t('Enterprise ID')}</TableHead>
                <TableHead>{t('Project ID')}</TableHead>
                <TableHead>{t('API key ID')}</TableHead>
                <TableHead>{t('Model')}</TableHead>
                <TableHead>{t('Usage')}</TableHead>
                <TableHead>{t('Voucher usage')}</TableHead>
                <TableHead>{t('Paid amount')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((record: ConsumptionRecord) => (
                <TableRow key={record.id}>
                  <TableCell>
                    {formatDateTimeObject(new Date(record.created_at * 1000))}
                  </TableCell>
                  <TableCell>{record.company_id}</TableCell>
                  <TableCell>{record.project_id}</TableCell>
                  <TableCell>{record.token_id}</TableCell>
                  <TableCell>{record.model_name}</TableCell>
                  <TableCell>{formatQuota(record.quota)}</TableCell>
                  <TableCell>{formatQuota(record.voucher_quota)}</TableCell>
                  <TableCell className='font-medium'>
                    {formatQuota(record.paid_quota)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <FinancePagination
            page={page}
            total={query.data?.total ?? 0}
            busy={query.isFetching}
            onPageChange={setPage}
          />
        </>
      )}
    </div>
  )
}

/**
 * Project budget exceptions. A capped project records consumption only when its
 * request hold covers the settled charge; when it does not, the request is
 * committed as an explicit exception and every later request on that project
 * fails closed until a reviewer resolves it. Without this screen the only way out
 * was a direct database edit, and the customer stayed blocked.
 */
export function FinanceBudgetReconciliations(props: {
  // Resolving is the backend "update" action; finance_entry does not have it, so
  // the dialog and the row button are hidden instead of failing on submit.
  canReconcile: boolean
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [filters, setFilters] = useState({
    companyId: '',
    projectId: '',
    userId: '',
    tokenId: '',
    requestId: '',
    includeResolved: false,
  })
  const [page, setPage] = useState(1)
  const [target, setTarget] = useState<ProjectBudgetReconciliation | null>(null)
  const [reason, setReason] = useState('')
  const query = useQuery({
    queryKey: ['finance', 'budget-reconciliations', filters, page],
    queryFn: () =>
      getProjectBudgetReconciliations(
        {
          company_id: positiveInt(filters.companyId),
          project_id: positiveInt(filters.projectId),
          user_id: positiveInt(filters.userId),
          token_id: positiveInt(filters.tokenId),
          request_id: filters.requestId.trim() || undefined,
          include_resolved: filters.includeResolved || undefined,
        },
        page,
        PAGE_SIZE
      ),
  })
  const resolveMutation = useMutation({
    mutationFn: async (input: { id: number; reason: string }) => {
      const response = await resolveProjectBudgetReconciliation(
        input.id,
        input.reason
      )
      if (!response.success) {
        throw new Error(response.message || t('Reconciliation failed'))
      }
    },
    onSuccess: async () => {
      toast.success(t('Project budget exception resolved'))
      setTarget(null)
      setReason('')
      await queryClient.invalidateQueries({
        queryKey: ['finance', 'budget-reconciliations'],
      })
    },
    onError: (error) => {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Reconciliation failed')
      )
    },
  })
  const items = query.data?.items ?? []
  const update = (name: keyof typeof filters, value: string) => {
    setFilters((previous) => ({ ...previous, [name]: value }))
    setPage(1)
  }

  return (
    <div className='space-y-3'>
      <div className='bg-card grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-6'>
        <div className='grid gap-1.5'>
          <Label htmlFor='reconcile-company'>{t('Enterprise ID')}</Label>
          <Input
            id='reconcile-company'
            inputMode='numeric'
            value={filters.companyId}
            onChange={(event) => update('companyId', event.target.value)}
          />
        </div>
        <div className='grid gap-1.5'>
          <Label htmlFor='reconcile-project'>{t('Project ID')}</Label>
          <Input
            id='reconcile-project'
            inputMode='numeric'
            value={filters.projectId}
            onChange={(event) => update('projectId', event.target.value)}
          />
        </div>
        <div className='grid gap-1.5'>
          <Label htmlFor='reconcile-user'>{t('Customer user ID')}</Label>
          <Input
            id='reconcile-user'
            inputMode='numeric'
            value={filters.userId}
            onChange={(event) => update('userId', event.target.value)}
          />
        </div>
        <div className='grid gap-1.5'>
          <Label htmlFor='reconcile-token'>{t('API key ID')}</Label>
          <Input
            id='reconcile-token'
            inputMode='numeric'
            value={filters.tokenId}
            onChange={(event) => update('tokenId', event.target.value)}
          />
        </div>
        <div className='grid gap-1.5'>
          <Label htmlFor='reconcile-request'>{t('Request ID')}</Label>
          <Input
            id='reconcile-request'
            value={filters.requestId}
            onChange={(event) => update('requestId', event.target.value)}
          />
        </div>
        <div className='flex items-end gap-2 pb-1'>
          <Switch
            id='reconcile-include-resolved'
            checked={filters.includeResolved}
            onCheckedChange={(checked) => {
              setFilters((previous) => ({
                ...previous,
                includeResolved: checked,
              }))
              setPage(1)
            }}
          />
          <Label htmlFor='reconcile-include-resolved'>
            {t('Include resolved')}
          </Label>
        </div>
      </div>
      {query.isLoading && <Skeleton className='h-40 w-full' />}
      {!query.isLoading && query.isError && (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void query.refetch()}
        />
      )}
      {!query.isLoading && !query.isError && items.length === 0 && (
        <Empty className='min-h-40 border-0'>
          <EmptyHeader>
            <EmptyTitle>{t('No budget exceptions')}</EmptyTitle>
            <EmptyDescription>
              {t('Every capped project request is covered by its budget hold.')}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {!query.isLoading && !query.isError && items.length > 0 && (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Time')}</TableHead>
                <TableHead>{t('Enterprise')}</TableHead>
                <TableHead>{t('Project')}</TableHead>
                <TableHead>{t('Customer user ID')}</TableHead>
                <TableHead>{t('Request ID')}</TableHead>
                <TableHead>{t('Reserved amount')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((item) => (
                <TableRow key={item.id}>
                  <TableCell>
                    {formatDateTimeObject(new Date(item.updated_at * 1000))}
                  </TableCell>
                  <TableCell className='max-w-40 truncate'>
                    {item.company_name || item.company_id || '-'}
                  </TableCell>
                  <TableCell className='max-w-40 truncate'>
                    {item.project_name || item.project_id}
                  </TableCell>
                  <TableCell>{item.username || item.user_id}</TableCell>
                  <TableCell className='text-muted-foreground max-w-44 truncate text-xs'>
                    {item.request_id}
                  </TableCell>
                  <TableCell>{formatQuota(item.reserved_quota)}</TableCell>
                  <TableCell>
                    <StatusBadge
                      label={t(
                        item.status === 'reconciled'
                          ? 'Reconciled'
                          : 'Pending review'
                      )}
                      variant={
                        item.status === 'reconciled' ? 'success' : 'warning'
                      }
                      copyable={false}
                    />
                  </TableCell>
                  <TableCell className='text-right'>
                    {item.status === 'reconciled' ||
                    !props.canReconcile ? null : (
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        onClick={() => setTarget(item)}
                      >
                        {t('Resolve')}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <FinancePagination
            page={page}
            total={query.data?.total ?? 0}
            busy={query.isFetching}
            onPageChange={setPage}
          />
        </>
      )}
      <Dialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open && !resolveMutation.isPending) {
            setTarget(null)
            setReason('')
          }
        }}
        title={t('Resolve project budget exception')}
        description={t(
          'Resolving unblocks the project. The reason is written to the immutable audit trail.'
        )}
        footer={
          <>
            <Button
              type='button'
              variant='outline'
              disabled={resolveMutation.isPending}
              onClick={() => {
                setTarget(null)
                setReason('')
              }}
            >
              {t('Cancel')}
            </Button>
            <Button
              type='button'
              disabled={resolveMutation.isPending || !reason.trim()}
              onClick={() => {
                if (!target) return
                resolveMutation.mutate({ id: target.id, reason: reason.trim() })
              }}
            >
              {resolveMutation.isPending
                ? t('Processing...')
                : t('Resolve exception')}
            </Button>
          </>
        }
      >
        <div className='grid gap-2'>
          <Label htmlFor='reconcile-reason'>{t('Reason')}</Label>
          <Textarea
            id='reconcile-reason'
            rows={3}
            autoFocus
            value={reason}
            disabled={resolveMutation.isPending}
            onChange={(event) => setReason(event.target.value)}
          />
        </div>
      </Dialog>
    </div>
  )
}

/**
 * Opening balance anchors reconciliation from the cut-over moment: without it the
 * ledger has no starting point, and a historical balance cannot be proven. The
 * backend keeps one snapshot per company, so the dialog explains that instead of
 * offering a number to type.
 */
export function OpeningBalanceDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [companyId, setCompanyId] = useState('')
  const [reason, setReason] = useState('')
  const [isSaving, setIsSaving] = useState(false)

  const submit = async () => {
    const id = positiveInt(companyId)
    if (!id) {
      toast.error(t('Enter a valid enterprise ID'))
      return
    }
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    setIsSaving(true)
    try {
      const response = await initializeOpeningBalance(id, reason.trim())
      if (!response.success) {
        throw new Error(response.message || t('Opening balance failed'))
      }
      toast.success(t('Opening balance recorded'))
      props.onOpenChange(false)
      setCompanyId('')
      setReason('')
      props.onSaved()
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Opening balance failed')
      )
    } finally {
      setIsSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={(open) => {
        if (!isSaving) props.onOpenChange(open)
      }}
      title={t('Record opening balance')}
      description={t(
        'Records the current balance as the starting point of the ledger. It is created once per enterprise.'
      )}
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            disabled={isSaving}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='button'
            disabled={isSaving}
            onClick={() => void submit()}
          >
            {isSaving ? t('Processing...') : t('Record opening balance')}
          </Button>
        </>
      }
    >
      <div className='grid gap-4 sm:grid-cols-2'>
        <div className='grid gap-2'>
          <Label htmlFor='opening-balance-company'>{t('Enterprise ID')}</Label>
          <Input
            id='opening-balance-company'
            inputMode='numeric'
            value={companyId}
            disabled={isSaving}
            onChange={(event) => setCompanyId(event.target.value)}
          />
        </div>
        <div className='grid gap-2 sm:col-span-2'>
          <Label htmlFor='opening-balance-reason'>{t('Reason')}</Label>
          <Input
            id='opening-balance-reason'
            value={reason}
            disabled={isSaving}
            onChange={(event) => setReason(event.target.value)}
          />
        </div>
      </div>
    </Dialog>
  )
}
