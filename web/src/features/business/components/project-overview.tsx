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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { BusinessCompany, BusinessProject } from '../types'

import {
  getBusinessCompanies,
  getBusinessProjectSummary,
  getCompanyProjects,
} from '../api'
import { parseChannelLimits, parseModelLimits } from '../lib/project-limits'
import { AssignSalesDialog } from './assign-sales-dialog'
import {
  ConfirmDeleteDialog,
  type DeleteTarget,
} from './business-delete-dialog'
import {
  CompanyMembersDialog,
  CreateCompanyDialog,
  EditCompanyDialog,
} from './company-management-dialogs'
import {
  BindTokenDialog,
  CreateProjectDialog,
  EditProjectDialog,
  ProjectReportDialog,
} from './project-management-dialogs'

export function ProjectOverview() {
  const queryClient = useQueryClient()
  const { t } = useTranslation()
  const [selectedCompanyId, setSelectedCompanyId] = useState<number | null>(
    null
  )
  const companiesQuery = useQuery({
    queryKey: ['business', 'companies'],
    queryFn: getBusinessCompanies,
    staleTime: 60 * 1000,
  })
  const companyData = companiesQuery.data
  const companyItems = companyData ?? []

  useEffect(() => {
    if (
      companyData &&
      companyData.length > 0 &&
      !companyData.some((company) => company.id === selectedCompanyId)
    ) {
      setSelectedCompanyId(companyData[0].id)
    }
  }, [companyData, selectedCompanyId])

  const [createOpen, setCreateOpen] = useState(false)
  const [createCompanyOpen, setCreateCompanyOpen] = useState(false)
  const [editingCompany, setEditingCompany] = useState<BusinessCompany | null>(
    null
  )
  const [deleteTarget, setDeleteTarget] = useState<DeleteTarget | null>(null)
  const [assignCompany, setAssignCompany] = useState<BusinessCompany | null>(
    null
  )
  const [membersCompany, setMembersCompany] = useState<BusinessCompany | null>(
    null
  )
  const [editingProject, setEditingProject] = useState<BusinessProject | null>(null)
  const [bindProject, setBindProject] = useState<BusinessProject | null>(null)
  const [reportProject, setReportProject] = useState<BusinessProject | null>(null)
  const invalidateCompanies = () => {
    queryClient.invalidateQueries({ queryKey: ['business', 'companies'] })
    queryClient.invalidateQueries({ queryKey: ['business', 'user-candidates'] })
  }
  // Must match the query key below exactly: TanStack Query invalidates by key
  // prefix, so a differently shaped key silently leaves the list stale.
  const invalidateProjects = () => {
    queryClient.invalidateQueries({
      queryKey: ['business', 'companies', selectedCompanyId, 'projects'],
    })
    queryClient.invalidateQueries({
      queryKey: ['business', 'project-summary'],
    })
    queryClient.invalidateQueries({ queryKey: ['business', 'project-tokens'] })
    queryClient.invalidateQueries({
      queryKey: ['business', 'project-token-candidates'],
    })
  }

  const projectsQuery = useQuery({
    queryKey: ['business', 'companies', selectedCompanyId, 'projects'],
    queryFn: () => getCompanyProjects(selectedCompanyId ?? 0),
    enabled: selectedCompanyId !== null,
    staleTime: 60 * 1000,
  })

  if (companiesQuery.isLoading) {
    return <ProjectOverviewSkeleton />
  }

  if (companiesQuery.isError) {
    return (
      <ErrorState
        className='min-h-56'
        title={t('Unable to load business data')}
        description={t('Try refreshing this panel.')}
        onRetry={() => void companiesQuery.refetch()}
      />
    )
  }

  if (companyItems.length === 0) {
    return (
      <>
        <Card>
          <CardHeader className='flex flex-row items-center justify-between gap-2'>
            <CardTitle>{t('Project overview')}</CardTitle>
            <Button
              type='button'
              size='sm'
              onClick={() => setCreateCompanyOpen(true)}
            >
              {t('Create enterprise customer')}
            </Button>
          </CardHeader>
          <CardContent>
            <Empty className='min-h-48 border-0'>
              <EmptyHeader>
                <EmptyTitle>{t('No enterprise customers available')}</EmptyTitle>
                <EmptyDescription>
                  {t('Create an enterprise customer before adding projects.')}
                </EmptyDescription>
              </EmptyHeader>
            </Empty>
          </CardContent>
        </Card>
        <CreateCompanyDialog
          open={createCompanyOpen}
          onOpenChange={setCreateCompanyOpen}
          onSaved={invalidateCompanies}
        />
      </>
    )
  }

  const selectedCompany = companyItems.find(
    (company) => company.id === selectedCompanyId
  )
  const projects = projectsQuery.data ?? []

  return (
    <>
      <Card>
      <CardHeader className='gap-3 sm:flex sm:flex-row sm:items-start sm:justify-between'>
        <div>
          <CardTitle>{t('Project overview')}</CardTitle>
          <CardDescription>
            {t('Review project budgets and safeguard thresholds by customer.')}
          </CardDescription>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <Select
            items={companyItems.map((company) => ({
              value: String(company.id),
              label: company.name,
            }))}
            value={selectedCompanyId === null ? null : String(selectedCompanyId)}
            onValueChange={(value) => {
              if (value) setSelectedCompanyId(Number(value))
            }}
          >
            <SelectTrigger className='w-full sm:w-64'>
              <SelectValue placeholder={t('Select an enterprise customer')} />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {companyItems.map((company) => (
                  <SelectItem key={company.id} value={String(company.id)}>
                    {company.name}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => setCreateCompanyOpen(true)}
          >
            {t('Create enterprise customer')}
          </Button>
          {selectedCompany ? (
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={() => setMembersCompany(selectedCompany)}
            >
              {t('Members')}
            </Button>
          ) : null}
          <button
            type='button'
            className='text-muted-foreground hover:text-foreground text-xs underline-offset-2 hover:underline'
            onClick={() => setAssignCompany(selectedCompany ?? null)}
          >
            {t('Assign sales owner')}
          </button>
          <button
            type='button'
            className='text-muted-foreground hover:text-foreground text-xs underline-offset-2 hover:underline'
            onClick={() => setEditingCompany(selectedCompany ?? null)}
          >
            {t('Edit enterprise customer')}
          </button>
          <button
            type='button'
            className='text-destructive hover:text-destructive/80 text-xs underline-offset-2 hover:underline'
            onClick={() => {
              if (!selectedCompany) return
              setDeleteTarget({
                kind: 'company',
                id: selectedCompany.id,
                name: selectedCompany.name,
                projectCount: projects.length,
              })
            }}
          >
            {t('Delete enterprise customer')}
          </button>
          {selectedCompanyId !== null && (
            <Button
              type='button'
              size='sm'
              onClick={() => setCreateOpen(true)}
            >
              {t('Create project')}
            </Button>
          )}
        </div>
      </CardHeader>
      <CardContent>
        {projectsQuery.isLoading && (
          <div className='grid gap-3 md:grid-cols-2'>
            <Skeleton className='h-36 w-full' />
            <Skeleton className='h-36 w-full' />
          </div>
        )}
        {!projectsQuery.isLoading && projectsQuery.isError && (
          <ErrorState
            className='min-h-48 border-0'
            title={t('Unable to load business data')}
            description={t('Try refreshing this panel.')}
            onRetry={() => void projectsQuery.refetch()}
          />
        )}
        {!projectsQuery.isLoading && !projectsQuery.isError && projects.length === 0 && (
          <Empty className='min-h-48 border-0'>
            <EmptyHeader>
              <EmptyTitle>{t('No projects found')}</EmptyTitle>
              <EmptyDescription>
                {t('No projects are configured for {{customer}}.', {
                  customer: selectedCompany?.name ?? '',
                })}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        )}
        {!projectsQuery.isLoading && !projectsQuery.isError && projects.length > 0 && (
          <div className='grid gap-3 md:grid-cols-2'>
            {projects.map((project) => (
              <ProjectCard
                key={project.id}
                project={project}
                onEdit={() => setEditingProject(project)}
                onManageKeys={() => setBindProject(project)}
                onReport={() => setReportProject(project)}
                onDelete={() =>
                  setDeleteTarget({
                    kind: 'project',
                    id: project.id,
                    name: project.name,
                  })
                }
              />
            ))}
          </div>
        )}
      </CardContent>
    </Card>

      {assignCompany ? (
        <AssignSalesDialog
          open={assignCompany !== null}
          onOpenChange={(open) => {
            if (!open) setAssignCompany(null)
          }}
          companyId={assignCompany.id}
          companyName={assignCompany.name}
          onSaved={() => {
            queryClient.invalidateQueries({
              queryKey: ['business', 'customer-assignment-history'],
            })
          }}
        />
      ) : null}
      {deleteTarget ? (
        <ConfirmDeleteDialog
          target={deleteTarget}
          onOpenChange={(open) => {
            if (!open) setDeleteTarget(null)
          }}
          onDeleted={() => {
            invalidateCompanies()
            invalidateProjects()
          }}
        />
      ) : null}
      {selectedCompanyId ? (
        <CreateProjectDialog
          open={createOpen}
          onOpenChange={setCreateOpen}
          companyId={selectedCompanyId}
          onSaved={invalidateProjects}
        />
      ) : null}
      <CreateCompanyDialog
        open={createCompanyOpen}
        onOpenChange={setCreateCompanyOpen}
        onSaved={invalidateCompanies}
      />
      {editingCompany ? (
        <EditCompanyDialog
          open={editingCompany !== null}
          onOpenChange={(open) => {
            if (!open) setEditingCompany(null)
          }}
          company={editingCompany}
          onSaved={invalidateCompanies}
        />
      ) : null}
      {membersCompany ? (
        <CompanyMembersDialog
          open={membersCompany !== null}
          onOpenChange={(open) => {
            if (!open) setMembersCompany(null)
          }}
          companyId={membersCompany.id}
          ownerUserId={membersCompany.owner_user_id}
          companyName={membersCompany.name}
          onSaved={invalidateCompanies}
        />
      ) : null}
      {editingProject ? (
        <EditProjectDialog
          open={editingProject !== null}
          onOpenChange={(open) => { if (!open) setEditingProject(null) }}
          project={editingProject}
          onSaved={invalidateProjects}
        />
      ) : null}
      {bindProject ? (
        <BindTokenDialog
          open={bindProject !== null}
          onOpenChange={(open) => { if (!open) setBindProject(null) }}
          projectId={bindProject.id}
          budgetQuota={bindProject.budget_quota}
          onSaved={invalidateProjects}
        />
      ) : null}
      {reportProject ? (
        <ProjectReportDialog
          open={reportProject !== null}
          onOpenChange={(open) => { if (!open) setReportProject(null) }}
          projectId={reportProject.id}
        />
      ) : null}
    </>
  )
}

function ProjectOverviewSkeleton() {
  return (
    <Card>
      <CardHeader>
        <Skeleton className='h-5 w-36' />
        <Skeleton className='h-4 w-72' />
      </CardHeader>
      <CardContent className='grid gap-3 md:grid-cols-2'>
        <Skeleton className='h-36 w-full' />
        <Skeleton className='h-36 w-full' />
      </CardContent>
    </Card>
  )
}

// A project card surfaces the numbers an operator actually asks about first —
// remaining budget, spend so far, and how many keys are attached — instead of
// forcing a trip through the report dialog. The summary is loaded lazily per
// card so a long project list does not fan out into N requests up front.
function ProjectCard(props: {
  project: BusinessProject
  onEdit: () => void
  onManageKeys: () => void
  onReport: () => void
  onDelete: () => void
}) {
  const { t } = useTranslation()
  const { project } = props
  const summaryQuery = useQuery({
    queryKey: ['business', 'project-summary', project.id],
    queryFn: () => getBusinessProjectSummary(project.id),
    staleTime: 60 * 1000,
    // A deleted project legitimately has no summary; retrying would only repeat
    // the same empty lookup.
    retry: false,
  })
  const summary = summaryQuery.data
  const capped = project.budget_quota > 0
  const consumed = summary?.consumed_quota ?? 0
  // Project budget is a cash cap; the backend compares it against paid quota,
  // so the remaining figure must use the same measure.
  const remaining = capped ? project.budget_quota - consumed : null
  const modelLimitCount = parseModelLimits(project.model_limits).length
  const channelLimitCount = parseChannelLimits(project.channel_limits).length

  return (
    <div className='rounded-lg border p-3'>
      <div className='flex items-start justify-between gap-3'>
        <div className='min-w-0'>
          <p className='truncate font-medium'>{project.name}</p>
          <p className='text-muted-foreground text-xs'>
            {t('Project ID')}: {project.id}
          </p>
        </div>
        <StatusBadge
          label={project.status === 1 ? t('Active') : t('Disabled')}
          variant={project.status === 1 ? 'success' : 'neutral'}
          copyable={false}
        />
      </div>

      <dl className='mt-3 grid grid-cols-2 gap-x-3 gap-y-2 text-sm'>
        <div>
          <dt className='text-muted-foreground text-xs'>
            {t('Project budget')}
          </dt>
          <dd className='mt-0.5 font-medium'>
            {capped ? formatQuota(project.budget_quota) : t('No cap')}
          </dd>
        </div>
        <div>
          <dt className='text-muted-foreground text-xs'>{t('Consumed')}</dt>
          <dd className='mt-0.5 font-medium'>
            {summaryQuery.isLoading ? '—' : formatQuota(consumed)}
          </dd>
        </div>
        <div>
          <dt className='text-muted-foreground text-xs'>
            {capped ? t('Remaining budget') : t('Low balance threshold')}
          </dt>
          <dd
            className={cn(
              'mt-0.5 font-medium',
              remaining !== null && remaining <= project.low_balance_quota
                ? 'text-destructive'
                : undefined
            )}
          >
            {capped
              ? formatQuota(Math.max(remaining ?? 0, 0))
              : formatQuota(project.low_balance_quota)}
          </dd>
        </div>
        <div>
          <dt className='text-muted-foreground text-xs'>{t('API keys')}</dt>
          <dd className='mt-0.5 font-medium'>
            {summary ? String(summary.token_count) : '—'}
          </dd>
        </div>
      </dl>

      <div className='text-muted-foreground mt-3 flex flex-wrap gap-x-3 gap-y-1 text-xs'>
        <span>
          {modelLimitCount > 0
            ? t('{{count}} models allowed', { count: modelLimitCount })
            : t('All models allowed')}
        </span>
        <span>
          {channelLimitCount > 0
            ? t('{{count}} channels allowed', { count: channelLimitCount })
            : t('All channels allowed')}
        </span>
      </div>

      <div className='mt-3 flex flex-wrap items-center gap-1'>
        <Button type='button' variant='outline' size='sm' onClick={props.onEdit}>
          {t('Edit')}
        </Button>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={props.onManageKeys}
        >
          {t('API keys')}
        </Button>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={props.onReport}
        >
          {t('Report')}
        </Button>
        <Button
          variant='ghost'
          size='sm'
          render={
            <a href={`/usage-logs/common?project_id=${project.id}`} />
          }
        >
          {t('Usage logs')}
          <ArrowRight className='size-3.5' />
        </Button>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='text-destructive hover:text-destructive ml-auto'
          onClick={props.onDelete}
        >
          <Trash2 className='size-3.5' />
          {t('Delete')}
        </Button>
      </div>
    </div>
  )
}