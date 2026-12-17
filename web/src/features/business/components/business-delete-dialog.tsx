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
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

import { deleteBusinessCompany, deleteBusinessProject } from '../api'

type DeleteTarget = {
  kind: 'company' | 'project'
  id: number
  name: string
  /** Number of attached keys, shown because deletion detaches rather than revokes. */
  keyCount?: number
  projectCount?: number
}

function ConfirmDeleteDialog(props: {
  target: DeleteTarget | null
  onOpenChange: (open: boolean) => void
  onDeleted: () => void
}) {
  const { t } = useTranslation()
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)
  const target = props.target

  const close = (open: boolean) => {
    if (!open) setReason('')
    props.onOpenChange(open)
  }

  const handleDelete = async () => {
    if (!target) return
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    setSaving(true)
    try {
      if (target.kind === 'project') {
        await deleteBusinessProject(target.id, reason.trim())
        toast.success(t('Project deleted'))
      } else {
        await deleteBusinessCompany(target.id, reason.trim())
        toast.success(t('Enterprise customer deleted'))
      }
      setReason('')
      props.onDeleted()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Delete failed')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={target !== null}
      onOpenChange={close}
      title={
        target?.kind === 'company'
          ? t('Delete enterprise customer')
          : t('Delete project')
      }
      description={t(
        'This action is recorded in the audit log and cannot be undone.'
      )}
      footer={
        <div className='flex justify-end gap-2'>
          <Button type='button' variant='outline' onClick={() => close(false)}>
            {t('Cancel')}
          </Button>
          <Button
            type='button'
            variant='destructive'
            onClick={handleDelete}
            disabled={saving}
          >
            {saving ? t('Deleting...') : t('Delete')}
          </Button>
        </div>
      }
    >
      {target ? (
        <div className='flex flex-col gap-4'>
          <p className='text-sm'>
            {t('You are about to delete {{name}}.', { name: target.name })}
          </p>
          <ul className='text-muted-foreground list-disc space-y-1 pl-5 text-xs'>
            {target.kind === 'project' ? (
              <>
                <li>
                  {t(
                    'Attached API keys are kept and become personal keys again; live traffic keeps working.'
                  )}
                </li>
                <li>
                  {t(
                    'Consumption records, ledger entries and statements stay intact for reconciliation.'
                  )}
                </li>
                {target.keyCount ? (
                  <li>
                    {t('{{count}} API keys will be detached.', {
                      count: target.keyCount,
                    })}
                  </li>
                ) : null}
              </>
            ) : (
              <>
                <li>
                  {t('The wallet account and its balance are not affected.')}
                </li>
                <li>
                  {t(
                    'Billing statements, ledgers and vouchers remain for auditing.'
                  )}
                </li>
                {target.projectCount ? (
                  <li className='text-destructive'>
                    {t(
                      'Delete the {{count}} remaining projects first.',
                      { count: target.projectCount }
                    )}
                  </li>
                ) : null}
              </>
            )}
          </ul>
          <div className='flex flex-col gap-1'>
            <Label>{t('Reason')} *</Label>
            <Textarea
              value={reason}
              onChange={(event) => setReason(event.currentTarget.value)}
              rows={2}
              placeholder={t('Reason for deletion')}
            />
          </div>
        </div>
      ) : null}
    </Dialog>
  )
}

export { ConfirmDeleteDialog }
export type { DeleteTarget }
