import { createFileRoute, redirect } from '@tanstack/react-router'

import { VoucherFinancePage } from '@/features/voucher'
import {
  VOUCHER_PERMISSION_ACTIONS,
  VOUCHER_PERMISSION_RESOURCE,
} from '@/features/voucher/api'
import { hasPermission } from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/finance/vouchers')({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()
    if (
      !hasPermission(
        auth.user,
        VOUCHER_PERMISSION_RESOURCE,
        VOUCHER_PERMISSION_ACTIONS.READ
      )
    ) {
      throw redirect({ to: '/403' })
    }
  },
  component: VoucherFinancePage,
})
