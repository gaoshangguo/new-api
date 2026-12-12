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
import { Download, Plus, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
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
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatQuota, formatTimestamp } from '@/lib/format'

import {
  confirmBillingStatement,
  exportBillingStatements,
  generateBillingStatement,
  getBillingStatements,
  previousStatementPeriod,
  STATEMENT_QUERY_KEY,
  type BillingStatement,
} from '../api'
import type { VoucherCompanyOption } from './voucher-grant-dialog'

const PERIOD_PATTERN = /^\d{4}-(0[1-9]|1[0-2])$/

export function StatementPanel(props: {
  companies: VoucherCompanyOption[]
  canGenerate: boolean
  canConfirm: boolean
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [generateOpen, setGenerateOpen] = useState(false)
  const [companyId, setCompanyId] = useState('')
  const [period, setPeriod] = useState(previousStatementPeriod())
  const [confirmCandidate, setConfirmCandidate] =
    useState<BillingStatement | null>(null)
  const [exporting, setExporting] = useState(false)

  const statementsQuery = useQuery({
    queryKey: STATEMENT_QUERY_KEY,
    queryFn: () => getBillingStatements({}),
  })

  const generateMutation = useMutation({
    mutationFn: (payload: { companyId: number; period: string }) =>
      generateBillingStatement({
        company_id: payload.companyId,
        period: payload.period,
      }),
    onSuccess: () => {
      toast.success(t('Billing statement generated'))
      setGenerateOpen(false)
      void queryClient.invalidateQueries({ queryKey: STATEMENT_QUERY_KEY })
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to generate billing statement'))
    },
  })

  const confirmMutation = useMutation({
    mutationFn: (id: number) => confirmBillingStatement(id),
    onSuccess: () => {
      toast.success(t('Billing statement confirmed'))
      setConfirmCandidate(null)
      void queryClient.invalidateQueries({ queryKey: STATEMENT_QUERY_KEY })
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to confirm billing statement'))
    },
  })

  const handleExport = async () => {
    setExporting(true)
    try {
      const blob = await exportBillingStatements({})
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = 'billing-statements.csv'
      document.body.append(anchor)
      anchor.click()
      anchor.remove()
      URL.revokeObjectURL(url)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Export failed')
      )
    } finally {
      setExporting(false)
    }
  }

  const statements = statementsQuery.data ?? []
  // Finance reads this table, so the enterprise is shown by name; the id stays
  // visible as a fallback when the company list has not loaded yet.
  const companyName = (id: number) => {
    const company = props.companies.find((item) => item.id === id)
    return company ? company.name : `#${id}`
  }

  return (
    <>
      <div className='mb-3 flex flex-wrap items-center justify-end gap-2'>
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={() => void handleExport()}
          disabled={exporting}
        >
          <Download className='size-4' />
          {exporting ? t('Processing...') : t('Export statements')}
        </Button>
        <Button
          type='button'
          size='icon-sm'
          variant='ghost'
          onClick={() => void statementsQuery.refetch()}
          disabled={statementsQuery.isFetching}
          aria-label={t('Refresh')}
        >
          <RefreshCw
            className={statementsQuery.isFetching ? 'animate-spin' : undefined}
          />
        </Button>
        {props.canGenerate ? (
          <Button
            type='button'
            size='sm'
            onClick={() => setGenerateOpen(true)}
          >
            <Plus className='size-4' />
            {t('Generate statement')}
          </Button>
        ) : null}
      </div>

      {statementsQuery.isLoading && (
        <div className='space-y-3'>
          {[0, 1, 2].map((index) => (
            <Skeleton key={index} className='h-10 w-full' />
          ))}
        </div>
      )}

      {!statementsQuery.isLoading && statements.length === 0 && (
        <Empty className='min-h-56 border-0'>
          <EmptyHeader>
            <EmptyTitle>{t('No billing statements yet')}</EmptyTitle>
            <EmptyDescription>
              {t(
                'Generate a statement per enterprise to settle the month. Voucher usage is excluded from the settlement amount.'
              )}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}

      {!statementsQuery.isLoading && statements.length > 0 && (
        <div className='overflow-x-auto rounded-lg border'>
          <Table aria-label={t('Billing statements')}>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Period')}</TableHead>
                <TableHead>{t('Company')}</TableHead>
                <TableHead>{t('Total usage')}</TableHead>
                <TableHead>{t('Voucher offset')}</TableHead>
                <TableHead>{t('Settlement amount')}</TableHead>
                <TableHead>{t('Expired vouchers')}</TableHead>
                <TableHead>{t('Gross margin')}</TableHead>
                <TableHead>{t('Discrepancy')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {statements.map((statement) => (
                <TableRow key={statement.id}>
                  <TableCell className='font-mono text-xs'>
                    {statement.period}
                  </TableCell>
                  <TableCell>{companyName(statement.company_id)}</TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuota(statement.total_usage_quota)}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuota(statement.voucher_quota)}
                  </TableCell>
                  <TableCell className='font-medium tabular-nums'>
                    {formatQuota(statement.paid_quota)}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuota(statement.expired_voucher_quota)}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuota(statement.gross_margin_quota)}
                  </TableCell>
                  <TableCell
                    className={
                      statement.discrepancy_quota === 0
                        ? 'tabular-nums'
                        : 'text-destructive tabular-nums'
                    }
                  >
                    {formatQuota(statement.discrepancy_quota)}
                  </TableCell>
                  <TableCell>
                    <StatusBadge
                      label={t(statement.status)}
                      variant={
                        statement.status === 'confirmed' ? 'success' : 'warning'
                      }
                      copyable={false}
                    />
                    {statement.confirmed_at > 0 ? (
                      <div className='text-muted-foreground mt-1 text-xs'>
                        {formatTimestamp(statement.confirmed_at)}
                      </div>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    <div className='flex justify-end'>
                      {props.canConfirm && statement.status === 'draft' ? (
                        <Button
                          type='button'
                          size='sm'
                          onClick={() => setConfirmCandidate(statement)}
                        >
                          {t('Confirm')}
                        </Button>
                      ) : null}
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <Dialog
        open={generateOpen}
        onOpenChange={setGenerateOpen}
        title={t('Generate statement')}
        description={t(
          'Statements aggregate settled usage only. Regenerating a draft replaces its figures; a confirmed statement stays frozen.'
        )}
        footer={
          <div className='flex justify-end gap-2'>
            <Button variant='outline' onClick={() => setGenerateOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button
              onClick={() => {
                if (!companyId) {
                  toast.error(t('Select an enterprise customer'))
                  return
                }
                if (!PERIOD_PATTERN.test(period)) {
                  toast.error(t('Enter the period as YYYY-MM'))
                  return
                }
                generateMutation.mutate({
                  companyId: Number(companyId),
                  period,
                })
              }}
              disabled={generateMutation.isPending}
            >
              {generateMutation.isPending ? t('Processing...') : t('Generate')}
            </Button>
          </div>
        }
      >
        <div className='grid gap-4 sm:grid-cols-2'>
          <div className='flex flex-col gap-1 sm:col-span-2'>
            <Label>{t('Enterprise customer')} *</Label>
            <select
              className='border-input bg-background h-9 rounded-md border px-3 text-sm'
              value={companyId}
              onChange={(event) => setCompanyId(event.currentTarget.value)}
            >
              <option value=''>{t('Select an enterprise customer')}</option>
              {props.companies.map((company) => (
                <option key={company.id} value={String(company.id)}>
                  {company.name} (#{company.id})
                </option>
              ))}
            </select>
          </div>
          <div className='flex flex-col gap-1'>
            <Label>{t('Period')} *</Label>
            <Input
              value={period}
              onChange={(event) => setPeriod(event.currentTarget.value)}
              placeholder='2026-10'
            />
          </div>
        </div>
      </Dialog>

      <ConfirmDialog
        open={confirmCandidate !== null}
        onOpenChange={(open) => {
          if (!open) setConfirmCandidate(null)
        }}
        title={t('Confirm billing statement')}
        desc={
          confirmCandidate
            ? t(
                'Confirm {{period}} for {{company}} at {{amount}}? A confirmed statement cannot be regenerated.',
                {
                  period: confirmCandidate.period,
                  company: companyName(confirmCandidate.company_id),
                  amount: formatQuota(confirmCandidate.paid_quota),
                }
              )
            : ''
        }
        confirmText={t('Confirm')}
        isLoading={confirmMutation.isPending}
        handleConfirm={() => {
          if (!confirmCandidate) return
          confirmMutation.mutate(confirmCandidate.id)
        }}
      />
    </>
  )
}
