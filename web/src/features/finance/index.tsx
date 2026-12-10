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
import {
  ArrowDownLeft,
  ArrowLeftRight,
  ArrowUpRight,
  Download,
  CalendarDays,
  Clock3,
  Plus,
  RefreshCw,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { hasPermission } from '@/lib/admin-permissions'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { downloadFinanceFile, getFinanceReport, syncFinance } from './api'
import { FinanceEntryDialog } from './components/entry-dialog'
import { FinanceImportPanel } from './components/import-panel'
import { FinanceLedger } from './components/ledger'
import { FinanceOverview } from './components/overview'
import { FinanceSettings } from './components/settings'
import { FinanceWalletSummary } from './components/wallet-summary'
import { financeToday } from './lib'
import type { FinanceEntry, FinanceKind } from './types'

export function Finance(): React.JSX.Element {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const user = useAuthStore((s) => s.auth.user)
  const canRead = hasPermission(user, 'finance', 'read'),
    canWrite = hasPermission(user, 'finance', 'write'),
    canManage = hasPermission(user, 'finance', 'manage'),
    canExport = hasPermission(user, 'finance', 'export')
  const [from, setFrom] = useState(financeToday().slice(0, 7)),
    [to, setTo] = useState(financeToday().slice(0, 7))
  const [tab, setTab] = useState('overview')
  const [expenseCategory, setExpenseCategory] = useState('')
  const [dialog, setDialog] = useState<{
    key: string
    kind: FinanceKind
    entry?: FinanceEntry
    related?: FinanceEntry
    wallet?: boolean
  } | null>(null)
  const client = useQueryClient()
  const sync = useQuery({
    queryKey: ['finance-sync'],
    queryFn: syncFinance,
    enabled: canRead,
    staleTime: 60000,
    refetchInterval: 60000,
    retry: false,
  })
  useEffect(() => {
    if (sync.dataUpdatedAt) {
      void client.invalidateQueries({ queryKey: ['finance'] })
    }
  }, [sync.dataUpdatedAt, client])
  const validRange =
    /^\d{4}-\d{2}$/.test(from) && /^\d{4}-\d{2}$/.test(to) && from <= to
  const report = useQuery({
    queryKey: ['finance', 'report', from, to],
    queryFn: () => getFinanceReport({ from, to }),
    enabled: canRead && validRange,
  })
  const exportMutation = useMutation({
    mutationFn: (summary: boolean) =>
      downloadFinanceFile(
        'export',
        `finance-${summary ? 'summary-' : ''}${from}-${to}.csv`,
        { from, to, view: summary ? 'summary' : undefined }
      ),
  })
  const newEntry = (kind: FinanceKind, wallet = false): void =>
    setDialog({ key: crypto.randomUUID(), kind, wallet })
  if (!canRead) return <ErrorState title={t('Access denied')} />
  return (
    <SectionPageLayout stackActionsOnMobile>
      <SectionPageLayout.Title>
        {t('Financial management')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        {canWrite && tab !== 'wallet' && (
          <div className='flex flex-wrap gap-2'>
            <Button
              variant='outline'
              size='sm'
              className='min-h-9'
              onClick={() => newEntry('income')}
            >
              <Plus className='size-4' aria-hidden />
              {t('Record income')}
            </Button>
            <Button
              size='sm'
              className='min-h-9'
              onClick={() => newEntry('expense')}
            >
              <Plus className='size-4' aria-hidden />
              {t('Record expense')}
            </Button>
          </div>
        )}
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='mx-auto flex w-full max-w-[1480px] min-w-0 flex-col gap-5 pb-2'>
          <div className='bg-card flex min-w-0 flex-col gap-4 rounded-lg border px-4 py-4'>
            <div className='flex flex-wrap items-end justify-between gap-4'>
              <div className='grid w-full min-w-0 grid-cols-1 items-end gap-3 sm:flex sm:w-auto sm:flex-wrap'>
                <div className='grid min-w-0 grid-cols-[4rem_minmax(0,1fr)] items-center gap-1.5 sm:grid-cols-1'>
                  <Label
                    htmlFor='finance-from'
                    className='text-muted-foreground text-xs'
                  >
                    {t('From month')}
                  </Label>
                  <Input
                    id='finance-from'
                    className='w-full min-w-0 sm:w-40'
                    type='month'
                    value={from}
                    onChange={(e) => setFrom(e.target.value)}
                  />
                </div>
                <div className='grid min-w-0 grid-cols-[4rem_minmax(0,1fr)] items-center gap-1.5 sm:grid-cols-1'>
                  <Label
                    htmlFor='finance-to'
                    className='text-muted-foreground text-xs'
                  >
                    {t('To month')}
                  </Label>
                  <Input
                    id='finance-to'
                    className='w-full min-w-0 sm:w-40'
                    type='month'
                    value={to}
                    onChange={(e) => setTo(e.target.value)}
                  />
                </div>
                <div className='bg-muted/50 flex flex-wrap gap-1 rounded-md p-1'>
                  <Button
                    variant='ghost'
                    size='sm'
                    className='h-7'
                    onClick={() => {
                      const month = financeToday().slice(0, 7)
                      setFrom(month)
                      setTo(month)
                    }}
                  >
                    <CalendarDays className='size-3.5' aria-hidden />
                    {t('Current month')}
                  </Button>
                  <Button
                    variant='ghost'
                    size='sm'
                    className='h-7'
                    onClick={() => {
                      setFrom(`${financeToday().slice(0, 4)}-01`)
                      setTo(financeToday().slice(0, 7))
                    }}
                  >
                    {t('This year')}
                  </Button>
                </div>
              </div>
              <div className='flex flex-wrap gap-2'>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={sync.isFetching}
                  onClick={() => void sync.refetch()}
                >
                  <RefreshCw
                    className={cn(
                      'size-4',
                      sync.isFetching && 'motion-safe:animate-spin'
                    )}
                    aria-hidden
                  />
                  {t('Sync income')}
                </Button>
                {canExport && tab === 'overview' && (
                  <Button
                    variant='outline'
                    size='sm'
                    disabled={!validRange || exportMutation.isPending}
                    onClick={() => exportMutation.mutate(tab === 'overview')}
                  >
                    <Download className='size-4' aria-hidden />
                    {t('Export report')}
                  </Button>
                )}
              </div>
            </div>
            {report.data && (
              <p className='text-muted-foreground flex flex-wrap items-center gap-x-1 gap-y-1 border-t pt-3 text-xs'>
                <Clock3 className='mr-1 size-3.5 shrink-0' aria-hidden />
                {t('Beijing time')} · {t('Last income sync')}:{' '}
                {report.data.synced_at
                  ? new Date(report.data.synced_at * 1000).toLocaleString(
                      locale,
                      { timeZone: 'Asia/Shanghai' }
                    )
                  : t('Not synchronized')}
              </p>
            )}
          </div>
          {sync.isError && (
            <Alert variant='destructive'>
              <AlertDescription>
                {t(
                  'Income synchronization failed. Displayed records may be incomplete; retry before relying on totals.'
                )}
              </AlertDescription>
            </Alert>
          )}
          {!validRange && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Invalid financial date range')}
            </p>
          )}

          {report.isPending && validRange && <LoadingState />}
          {report.isError && (
            <ErrorState onRetry={() => void report.refetch()} />
          )}
          {report.data && validRange && (
            <Tabs
              className='min-w-0 gap-5'
              value={tab}
              onValueChange={(value) => {
                if (value === 'expense') setExpenseCategory('')
                setTab(String(value))
              }}
            >
              <div className='min-w-0 overflow-x-auto border-b pb-1'>
                <TabsList
                  aria-label={t('Financial management')}
                  variant='line'
                  className='w-max min-w-full justify-start gap-1'
                >
                  {[
                    { value: 'overview', label: t('Monthly overview') },
                    { value: 'income', label: t('Income records') },
                    { value: 'expense', label: t('Expense management') },
                    { value: 'wallet', label: t('Crypto wallet') },
                    { value: 'refunds', label: t('Refund records') },
                    { value: 'history', label: t('Historical ledger') },
                    { value: 'rules', label: t('Financial rules') },
                  ].map((item) => (
                    <TabsTrigger
                      className='h-9 flex-none px-3 text-xs sm:text-sm'
                      key={item.value}
                      value={item.value}
                    >
                      {item.label}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </div>
              <TabsContent value='overview'>
                <FinanceOverview
                  report={report.data}
                  onExpenseCategory={(category) => {
                    setExpenseCategory(category)
                    setTab('expense')
                  }}
                  onMonth={(month) => {
                    setFrom(month)
                    setTo(month)
                  }}
                />
              </TabsContent>
              <TabsContent value='income'>
                <p className='text-muted-foreground mb-4 text-sm'>
                  {t(
                    'Platform payments are recorded once. Balance purchases and gifted credit are excluded.'
                  )}
                </p>
                <FinanceLedger
                  canExport={canExport}
                  categories={report.data.categories}
                  key={`income:${from}:${to}`}
                  filter={{ from, to, kind: 'income' }}
                  canWrite={canWrite}
                  onEdit={(entry) =>
                    setDialog({
                      key: String(entry.id),
                      kind: entry.kind,
                      entry,
                    })
                  }
                  onRefund={(entry, kind) =>
                    setDialog({
                      key: crypto.randomUUID(),
                      kind,
                      related: entry,
                    })
                  }
                />
              </TabsContent>
              <TabsContent value='expense'>
                <FinanceLedger
                  canExport={canExport}
                  categories={report.data.categories}
                  key={`expense:${from}:${to}:${expenseCategory}`}
                  filter={{
                    from,
                    to,
                    kind: 'expense',
                    category: expenseCategory,
                  }}
                  canWrite={canWrite}
                  onEdit={(entry) =>
                    setDialog({
                      key: String(entry.id),
                      kind: entry.kind,
                      entry,
                    })
                  }
                  onRefund={(entry, kind) =>
                    setDialog({
                      key: crypto.randomUUID(),
                      kind,
                      related: entry,
                    })
                  }
                />
              </TabsContent>
              <TabsContent value='wallet' className='space-y-4'>
                <FinanceWalletSummary summary={report.data.summary}>
                  {canWrite && (
                    <div className='flex flex-wrap gap-2'>
                      <Button
                        size='sm'
                        onClick={() => newEntry('income', true)}
                      >
                        <ArrowDownLeft aria-hidden />
                        {t('Receive crypto')}
                      </Button>
                      <Button
                        variant='outline'
                        size='sm'
                        onClick={() => newEntry('expense', true)}
                      >
                        <ArrowUpRight aria-hidden />
                        {t('Spend crypto')}
                      </Button>
                      <Button
                        variant='outline'
                        size='sm'
                        onClick={() => newEntry('wallet_exchange', true)}
                      >
                        <ArrowLeftRight aria-hidden />
                        {t('Convert to CNY')}
                      </Button>
                      <Button
                        variant='ghost'
                        size='sm'
                        onClick={() => newEntry('opening_balance')}
                      >
                        {t('Opening balance')}
                      </Button>
                    </div>
                  )}
                </FinanceWalletSummary>
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'Balances use recorded transactions and any opening balance.'
                  )}
                </p>
                <FinanceLedger
                  canExport={canExport}
                  categories={report.data.categories}
                  key={`wallet:${from}:${to}`}
                  filter={{ from, to, kind: 'wallet' }}
                  canWrite={canWrite}
                  onEdit={(entry) =>
                    setDialog({
                      key: String(entry.id),
                      kind: entry.kind,
                      entry,
                    })
                  }
                />
              </TabsContent>
              <TabsContent value='refunds'>
                <FinanceLedger
                  canExport={canExport}
                  categories={report.data.categories}
                  key={`refunds:${from}:${to}`}
                  filter={{ from, to, kind: 'refunds' }}
                  canWrite={canWrite}
                  onEdit={(entry) =>
                    setDialog({
                      key: String(entry.id),
                      kind: entry.kind,
                      entry,
                    })
                  }
                  onRefund={(entry, kind) =>
                    setDialog({
                      key: crypto.randomUUID(),
                      kind,
                      related: entry,
                    })
                  }
                />
              </TabsContent>
              <TabsContent value='history'>
                <FinanceImportPanel canManage={canManage} />
                <div className='mt-6'>
                  <FinanceLedger
                    canExport={canExport}
                    categories={report.data.categories}
                    key={`history:${from}:${to}`}
                    filter={{ from, to, source: 'import' }}
                    canWrite={canWrite}
                    onEdit={(entry) =>
                      setDialog({
                        key: String(entry.id),
                        kind: entry.kind,
                        entry,
                      })
                    }
                    onRefund={(entry, kind) =>
                      setDialog({
                        key: crypto.randomUUID(),
                        kind,
                        related: entry,
                      })
                    }
                  />
                </div>
              </TabsContent>
              <TabsContent value='rules'>
                <FinanceSettings
                  report={report.data}
                  month={to}
                  canManage={canManage}
                />
              </TabsContent>
            </Tabs>
          )}
        </div>
        {dialog && (
          <FinanceEntryDialog
            categories={report.data?.categories ?? []}
            key={dialog.key}
            kind={dialog.kind}
            entry={dialog.entry}
            related={dialog.related}
            wallet={dialog.wallet}
            onClose={() => setDialog(null)}
          />
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
