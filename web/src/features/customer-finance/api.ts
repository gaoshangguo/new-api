import { api } from '@/lib/api'

export type CustomerFinanceFilter = {
  project_id?: number
  token_id?: number
  model_name?: string
  start_at?: number
  end_at?: number
}

export type BalanceLedgerRecord = {
  id: number
  project_id: number
  token_id: number
  amount: number
  /**
   * Signed project usage attached to a consumption ledger row. A consumption
   * row deliberately carries amount 0 (see appendBusinessConsumptionLedgerInTx),
   * so this is the only field that shows how much a request actually cost.
   */
  usage_quota: number
  entry_type: string
  balance_after: number
  balance_snapshot_available: boolean
  created_at: number
}

export type ConsumptionRecord = {
  id: number
  project_id: number
  token_id: number
  quota: number
  voucher_quota: number
  paid_quota: number
  model_name: string
  created_at: number
}

type ApiResponse<T> = {
  success: boolean
  message?: string
  data?: T
}

type PageResult<T> = {
  items?: T[]
  records?: T[]
  total?: number
}

export const CUSTOMER_FINANCE_PAGE_SIZE = 20

// The backend paginates with p/page_size and answers with { items, total }.
// Reading only `items` used to hide the total, so the page could not tell an
// empty result from a page that simply had nothing on it.
function pageResult<T>(response: ApiResponse<PageResult<T>>): {
  items: T[]
  total: number
} {
  const page = response.data
  return {
    items: page?.items ?? page?.records ?? [],
    total: page?.total ?? 0,
  }
}

export async function getMyBalanceLedgers(
  filter: CustomerFinanceFilter,
  page: number
): Promise<{ items: BalanceLedgerRecord[]; total: number }> {
  const response = await api.get<ApiResponse<PageResult<BalanceLedgerRecord>>>(
    '/api/business/self/ledger',
    {
      params: {
        ...filter,
        p: page,
        page_size: CUSTOMER_FINANCE_PAGE_SIZE,
      },
    }
  )
  return pageResult(response.data)
}

export async function getMyBusinessConsumptions(
  filter: CustomerFinanceFilter,
  page: number
): Promise<{ items: ConsumptionRecord[]; total: number }> {
  const response = await api.get<ApiResponse<PageResult<ConsumptionRecord>>>(
    '/api/business/self/consumption',
    {
      params: {
        ...filter,
        p: page,
        page_size: CUSTOMER_FINANCE_PAGE_SIZE,
      },
    }
  )
  return pageResult(response.data)
}
