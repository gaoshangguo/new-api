import { useQuery } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  FileSpreadsheet,
  Receipt,
  Wallet,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { BillingReportExportDialog } from '@/features/finance/components/billing-report-export-dialog'
import { ledgerEntryLabelKey } from '@/features/finance/lib/ledger-entry-types'
import { formatQuota } from '@/lib/format'
import { formatDateTimeObject } from '@/lib/time'

import {
  CUSTOMER_FINANCE_PAGE_SIZE,
  type CustomerFinanceFilter,
  getMyBalanceLedgers,
  getMyBusinessConsumptions,
} from './api'

type FilterForm = {
  projectId: string
  tokenId: string
  modelName: string
  startAt: string
  endAt: string
}

const initialFilter: FilterForm = {
  projectId: '',
  tokenId: '',
  modelName: '',
  startAt: '',
  endAt: '',
}

function toFilter(values: FilterForm): CustomerFinanceFilter {
  const projectId = Number(values.projectId)
  const tokenId = Number(values.tokenId)
  const startAt = values.startAt ? new Date(values.startAt).getTime() : 0
  const endAt = values.endAt ? new Date(values.endAt).getTime() : 0
  return {
    project_id:
      Number.isSafeInteger(projectId) && projectId > 0 ? projectId : undefined,
    token_id:
      Number.isSafeInteger(tokenId) && tokenId > 0 ? tokenId : undefined,
    model_name: values.modelName.trim() || undefined,
    start_at: startAt > 0 ? Math.floor(startAt / 1000) : undefined,
    end_at: endAt > 0 ? Math.floor(endAt / 1000) : undefined,
  }
}

function Pagination(props: {
  page: number
  total: number
  busy: boolean
  onPageChange: (page: number) => void
}) {
  const { t } = useTranslation()
  const pageCount = Math.max(
    1,
    Math.ceil(props.total / CUSTOMER_FINANCE_PAGE_SIZE)
  )
  if (props.total <= CUSTOMER_FINANCE_PAGE_SIZE) return null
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

/**
 * Customer financial details. Both tabs read the two projections the platform
 * actually writes: BalanceLedger (credits, adjustments and usage associations)
 * and BusinessConsumption (per-request usage).
 *
 * A consumption association is only written for a token bound to a project, so
 * an empty table must be explained instead of rendering a blank area that looks
 * like a failed request.
 */
export function CustomerFinancePage() {
  const { t } = useTranslation()
  const [form, setForm] = useState(initialFilter)
  const [filter, setFilter] = useState<CustomerFinanceFilter>({})
  const [ledgerPage, setLedgerPage] = useState(1)
  const [consumptionPage, setConsumptionPage] = useState(1)
  const [reportExportOpen, setReportExportOpen] = useState(false)

  const ledgerQuery = useQuery({
    queryKey: ['customer-finance', 'ledger', filter, ledgerPage],
    queryFn: () => getMyBalanceLedgers(filter, ledgerPage),
  })
  const consumptionQuery = useQuery({
    queryKey: ['customer-finance', 'consumption', filter, consumptionPage],
    queryFn: () => getMyBusinessConsumptions(filter, consumptionPage),
  })

  const ledgers = ledgerQuery.data?.items ?? []
  const consumptions = consumptionQuery.data?.items ?? []

  const updateForm = (name: keyof FilterForm, value: string) => {
    setForm((previous) => ({ ...previous, [name]: value }))
  }

  const applyFilters = () => {
    setFilter(toFilter(form))
    setLedgerPage(1)
    setConsumptionPage(1)
  }

  const renderLedgerBody = () => {
    if (ledgerQuery.isLoading) {
      return (
        <div className='flex justify-center py-10'>
          <Spinner />
        </div>
      )
    }
    if (ledgerQuery.isError) {
      return (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void ledgerQuery.refetch()}
        />
      )
    }
    if (ledgers.length === 0) {
      return (
        <EmptyState
          icon={Wallet}
          title={t('No Data')}
          description={t(
            'The balance ledger records credits, adjustments and the usage of API keys bound to a project.'
          )}
        />
      )
    }
    return (
      <>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('Time')}</TableHead>
              <TableHead>{t('Entry type')}</TableHead>
              <TableHead>{t('Project ID')}</TableHead>
              <TableHead>{t('API key ID')}</TableHead>
              <TableHead>{t('Amount')}</TableHead>
              <TableHead>{t('Usage')}</TableHead>
              <TableHead>{t('Balance')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {ledgers.map((item) => (
              <TableRow key={item.id}>
                <TableCell>
                  {formatDateTimeObject(new Date(item.created_at * 1000))}
                </TableCell>
                <TableCell>{t(ledgerEntryLabelKey(item.entry_type))}</TableCell>
                <TableCell>{item.project_id || '-'}</TableCell>
                <TableCell>{item.token_id || '-'}</TableCell>
                <TableCell>
                  {item.amount === 0 ? '-' : formatQuota(item.amount)}
                </TableCell>
                <TableCell>
                  {item.usage_quota === 0 ? '-' : formatQuota(item.usage_quota)}
                </TableCell>
                <TableCell>
                  {item.balance_snapshot_available
                    ? formatQuota(item.balance_after)
                    : '-'}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <Pagination
          page={ledgerPage}
          total={ledgerQuery.data?.total ?? 0}
          busy={ledgerQuery.isFetching}
          onPageChange={setLedgerPage}
        />
      </>
    )
  }

  const renderConsumptionBody = () => {
    if (consumptionQuery.isLoading) {
      return (
        <div className='flex justify-center py-10'>
          <Spinner />
        </div>
      )
    }
    if (consumptionQuery.isError) {
      return (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void consumptionQuery.refetch()}
        />
      )
    }
    if (consumptions.length === 0) {
      return (
        <EmptyState
          icon={Receipt}
          title={t('No Data')}
          description={t(
            'Usage is recorded per request for API keys bound to a project. Use a project key or clear the filters to see records.'
          )}
        />
      )
    }
    return (
      <>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('Time')}</TableHead>
              <TableHead>{t('Project ID')}</TableHead>
              <TableHead>{t('API key ID')}</TableHead>
              <TableHead>{t('Model')}</TableHead>
              <TableHead>{t('Usage')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {consumptions.map((item) => (
              <TableRow key={item.id}>
                <TableCell>
                  {formatDateTimeObject(new Date(item.created_at * 1000))}
                </TableCell>
                <TableCell>{item.project_id}</TableCell>
                <TableCell>{item.token_id}</TableCell>
                <TableCell>{item.model_name}</TableCell>
                <TableCell>{formatQuota(item.quota)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <Pagination
          page={consumptionPage}
          total={consumptionQuery.data?.total ?? 0}
          busy={consumptionQuery.isFetching}
          onPageChange={setConsumptionPage}
        />
      </>
    )
  }

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Financial details')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setReportExportOpen(true)}
          >
            <FileSpreadsheet className='size-4' />
            {t('Export billing report')}
          </Button>
        </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='space-y-4'>
          <div className='bg-card grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-5'>
            <Input
              inputMode='numeric'
              placeholder={t('Project ID')}
              value={form.projectId}
              onChange={(event) => updateForm('projectId', event.target.value)}
            />
            <Input
              inputMode='numeric'
              placeholder={t('API key ID')}
              value={form.tokenId}
              onChange={(event) => updateForm('tokenId', event.target.value)}
            />
            <Input
              placeholder={t('Model name')}
              value={form.modelName}
              onChange={(event) => updateForm('modelName', event.target.value)}
            />
            <Input
              type='datetime-local'
              aria-label={t('Start time')}
              value={form.startAt}
              onChange={(event) => updateForm('startAt', event.target.value)}
            />
            <Input
              type='datetime-local'
              aria-label={t('End time')}
              value={form.endAt}
              onChange={(event) => updateForm('endAt', event.target.value)}
            />
            <Button
              className='sm:col-span-2 lg:col-span-5'
              onClick={applyFilters}
            >
              {t('Apply filters')}
            </Button>
          </div>
          <Tabs defaultValue='ledger'>
            <TabsList>
              <TabsTrigger value='ledger'>{t('Ledger')}</TabsTrigger>
              <TabsTrigger value='consumption'>{t('Consumption')}</TabsTrigger>
            </TabsList>
            <TabsContent value='ledger'>{renderLedgerBody()}</TabsContent>
            <TabsContent value='consumption'>
              {renderConsumptionBody()}
            </TabsContent>
          </Tabs>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
      <BillingReportExportDialog
        open={reportExportOpen}
        onOpenChange={setReportExportOpen}
        source='self'
      />
    </>
  )
}
