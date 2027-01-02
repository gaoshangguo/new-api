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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import {
  exportFinanceBillingReport,
  exportMyBillingReport,
  exportSalesCustomerBillingReport,
} from '../api'
import {
  buildBillingReportFilename,
  defaultBillingReportDates,
  readExportedExcelError,
  type BillingReportType,
} from '../lib/billing-report'

type BillingReportExportSource = 'finance' | 'self' | 'sales'

type BillingReportExportDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  source: BillingReportExportSource
  companyId?: number
  companyName?: string
}

const REPORT_LABELS: Record<BillingReportType, string> = {
  user: 'User bill',
  company: 'Enterprise customer bill',
  channel: 'Upstream channel bill',
}

function availableReports(source: BillingReportExportSource): BillingReportType[] {
  if (source === 'finance') return ['user', 'company', 'channel']
  if (source === 'self') return ['user', 'company']
  return ['company']
}

function optionalPositiveInt(value: string): number | undefined {
  const parsed = Number(value)
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : undefined
}

export function BillingReportExportDialog(
  props: BillingReportExportDialogProps
) {
  const { t } = useTranslation()
  const defaults = defaultBillingReportDates()
  const [startDate, setStartDate] = useState(defaults.startDate)
  const [endDate, setEndDate] = useState(defaults.endDate)
  const [selectedReports, setSelectedReports] = useState<BillingReportType[]>(
    () => availableReports(props.source)
  )
  const [companyId, setCompanyId] = useState('')
  const [userId, setUserId] = useState('')
  const [channelId, setChannelId] = useState('')
  const [isExporting, setIsExporting] = useState(false)
  const reports = availableReports(props.source)

  const toggleReport = (reportType: BillingReportType, checked: boolean) => {
    setSelectedReports((current) => {
      if (checked) {
        return current.includes(reportType)
          ? current
          : [...current, reportType]
      }
      return current.filter((item) => item !== reportType)
    })
  }

  const handleExport = async () => {
    if (!startDate || !endDate) {
      toast.error(t('Start date and end date are required'))
      return
    }
    if (startDate > endDate) {
      toast.error(t('Start time must not be after end time'))
      return
    }
    if (selectedReports.length === 0) {
      toast.error(t('Select at least one report'))
      return
    }
    if (props.source === 'sales' && !props.companyId) {
      toast.error(t('Company is required'))
      return
    }
    setIsExporting(true)
    try {
      const params = {
        start_date: startDate,
        end_date: endDate,
        report_types: selectedReports.join(','),
      }
      let blob: Blob
      if (props.source === 'finance') {
        blob = await exportFinanceBillingReport({
          ...params,
          company_id: optionalPositiveInt(companyId),
          user_id: optionalPositiveInt(userId),
          channel_id: optionalPositiveInt(channelId),
        })
      } else if (props.source === 'self') {
        blob = await exportMyBillingReport(params)
      } else {
        blob = await exportSalesCustomerBillingReport(
          props.companyId as number,
          params
        )
      }
      const workbook = await readExportedExcelError(blob)
      const url = URL.createObjectURL(workbook)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = buildBillingReportFilename(startDate, endDate)
      document.body.append(anchor)
      anchor.click()
      anchor.remove()
      URL.revokeObjectURL(url)
      toast.success(t('Billing report exported.'))
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Billing report export failed')
      )
    } finally {
      setIsExporting(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Export billing report')}
      description={t(
        'Export an Excel workbook with the selected report tabs for the chosen period.'
      )}
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            disabled={isExporting}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='button'
            disabled={isExporting}
            onClick={() => void handleExport()}
          >
            {isExporting ? t('Processing...') : t('Export billing report')}
          </Button>
        </>
      }
    >
      <div className='grid gap-4'>
        {props.source === 'sales' && props.companyName ? (
          <p className='bg-muted/40 text-muted-foreground rounded-md px-3 py-2 text-xs'>
            {t('Exported for customer: {{name}}', {
              name: props.companyName,
            })}
          </p>
        ) : null}
        <div className='grid gap-4 sm:grid-cols-2'>
          <div className='grid gap-2'>
            <Label htmlFor='billing-report-start-date'>{t('Start date')}</Label>
            <Input
              id='billing-report-start-date'
              type='date'
              value={startDate}
              onChange={(event) => setStartDate(event.target.value)}
            />
          </div>
          <div className='grid gap-2'>
            <Label htmlFor='billing-report-end-date'>{t('End date')}</Label>
            <Input
              id='billing-report-end-date'
              type='date'
              value={endDate}
              onChange={(event) => setEndDate(event.target.value)}
            />
          </div>
        </div>
        <div className='grid gap-2'>
          <Label>{t('Report tabs')}</Label>
          <div className='flex flex-wrap gap-4'>
            {reports.map((reportType) => (
              <label
                key={reportType}
                className='flex items-center gap-2 text-sm'
                htmlFor={`billing-report-type-${reportType}`}
              >
                <Checkbox
                  id={`billing-report-type-${reportType}`}
                  checked={selectedReports.includes(reportType)}
                  onCheckedChange={(checked) =>
                    toggleReport(reportType, checked === true)
                  }
                />
                <span>{t(REPORT_LABELS[reportType])}</span>
              </label>
            ))}
          </div>
        </div>
        {props.source === 'finance' ? (
          <div className='grid gap-4 sm:grid-cols-3'>
            <div className='grid gap-2'>
              <Label htmlFor='billing-report-company'>{t('Enterprise ID')}</Label>
              <Input
                id='billing-report-company'
                inputMode='numeric'
                value={companyId}
                onChange={(event) => setCompanyId(event.target.value)}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='billing-report-user'>{t('Customer user ID')}</Label>
              <Input
                id='billing-report-user'
                inputMode='numeric'
                value={userId}
                onChange={(event) => setUserId(event.target.value)}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='billing-report-channel'>{t('Channel ID')}</Label>
              <Input
                id='billing-report-channel'
                inputMode='numeric'
                value={channelId}
                onChange={(event) => setChannelId(event.target.value)}
              />
            </div>
          </div>
        ) : null}
        <p className='text-muted-foreground text-xs'>
          {t(
            'Only report tabs supported by the current account are available.'
          )}
        </p>
      </div>
    </Dialog>
  )
}
