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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { handleServerError } from '@/lib/handle-server-error'

import {
  createAdminLotteryBatch,
  grantAdminLotteryDraws,
  listAdminLotteryBatches,
  toggleAdminLotteryBatch,
} from '../api'
import {
  UserSearchPicker,
  type SelectedLotteryUser,
} from './user-search-picker'

export function GrantsTab() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [selectedUser, setSelectedUser] = useState<SelectedLotteryUser | null>(
    null
  )
  const [grantCount, setGrantCount] = useState('1')
  const [grantExpireDays, setGrantExpireDays] = useState('7')
  const [grantNote, setGrantNote] = useState('')

  const [batchTitle, setBatchTitle] = useState('')
  const [batchBucket, setBatchBucket] = useState<'daily' | 'bonus'>('bonus')
  const [batchCount, setBatchCount] = useState('1')
  const [batchExpireDays, setBatchExpireDays] = useState('7')
  const [batchActiveDays, setBatchActiveDays] = useState('7')
  const [batchRequireTopup, setBatchRequireTopup] = useState(true)
  const [batchMaxClaims, setBatchMaxClaims] = useState('1000')

  const batchesQuery = useQuery({
    queryKey: ['lottery-admin', 'batches'],
    queryFn: listAdminLotteryBatches,
  })

  const grantMutation = useMutation({
    mutationFn: () =>
      grantAdminLotteryDraws({
        user_id: selectedUser?.id ?? 0,
        count: Number.parseInt(grantCount, 10) || 0,
        expire_days: Number.parseInt(grantExpireDays, 10) || 0,
        note: grantNote,
      }),
    onSuccess: () => {
      toast.success(t('Bonus draws granted'))
      setSelectedUser(null)
      setGrantNote('')
    },
    onError: (err) => handleServerError(err, t('Failed to grant draws')),
  })

  const createBatchMutation = useMutation({
    mutationFn: () => {
      const expireDays = Number.parseInt(batchExpireDays, 10) || 0
      const expiresAt =
        expireDays > 0 ? Math.floor(Date.now() / 1000) + expireDays * 86400 : 0
      return createAdminLotteryBatch({
        title: batchTitle,
        bucket_type: batchBucket,
        draw_count: Number.parseInt(batchCount, 10) || 0,
        expires_at: expiresAt,
        require_active_days: Number.parseInt(batchActiveDays, 10) || 0,
        require_has_topup: batchRequireTopup,
        max_claims: Number.parseInt(batchMaxClaims, 10) || 0,
      })
    },
    onSuccess: () => {
      toast.success(t('Global grant batch created'))
      setBatchTitle('')
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
    },
    onError: (err) => handleServerError(err, t('Failed to create batch')),
  })

  const toggleMutation = useMutation({
    mutationFn: (vars: { id: number; isActive: boolean }) =>
      toggleAdminLotteryBatch(vars.id, vars.isActive),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
    },
    onError: (err) => handleServerError(err, t('Failed to update batch')),
  })

  let batchesBody: React.ReactNode
  if (batchesQuery.isLoading) {
    batchesBody = <LoadingState message={t('Loading batches...')} />
  } else if (batchesQuery.error) {
    batchesBody = (
      <ErrorState
        title={t('Failed to load batches')}
        onRetry={() => void batchesQuery.refetch()}
      />
    )
  } else if (!batchesQuery.data || batchesQuery.data.length === 0) {
    batchesBody = (
      <EmptyState
        title={t('No global batches yet')}
        description={t('Created grant batches will appear here.')}
      />
    )
  } else {
    batchesBody = (
      <div className='overflow-x-auto rounded-md border'>
        <table className='w-full text-sm'>
          <thead className='bg-muted/50 border-b text-xs'>
            <tr>
              <th className='px-3 py-2 text-left'>{t('Title')}</th>
              <th className='px-3 py-2 text-left'>{t('Bucket')}</th>
              <th className='px-3 py-2 text-right'>{t('Draws')}</th>
              <th className='px-3 py-2 text-right'>{t('Claims')}</th>
              <th className='px-3 py-2 text-left'>{t('Active')}</th>
            </tr>
          </thead>
          <tbody>
            {batchesQuery.data.map((b) => (
              <tr
                key={b.id}
                className='hover:bg-muted/30 border-b transition-colors last:border-0'
              >
                <td className='px-3 py-2 font-medium'>{b.title}</td>
                <td className='px-3 py-2'>
                  <Badge variant='outline'>
                    {b.bucket_type === 'daily'
                      ? t('Daily Bucket')
                      : t('Bonus Bucket')}
                  </Badge>
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {b.draw_count}
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {b.claimed_count} / {b.max_claims > 0 ? b.max_claims : '∞'}
                </td>
                <td className='px-3 py-2'>
                  <Switch
                    aria-label={b.title}
                    disabled={toggleMutation.isPending}
                    checked={b.is_active}
                    onCheckedChange={(checked) =>
                      toggleMutation.mutate({
                        id: b.id,
                        isActive: checked,
                      })
                    }
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }

  return (
    <div className='space-y-6'>
      <Card>
        <CardHeader>
          <CardTitle className='text-base'>
            {t('Direct User Bonus Grant')}
          </CardTitle>
          <CardDescription>
            {t(
              'Adds bonus draw chances directly to a specific user bonus bucket.'
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className='grid items-end gap-4 sm:grid-cols-2 xl:grid-cols-[2fr_1fr_1fr_1.5fr_auto]'>
          <div className='space-y-1'>
            <Label htmlFor='lottery-grant-user'>{t('User')}</Label>
            <UserSearchPicker
              id='lottery-grant-user'
              value={selectedUser}
              onChange={setSelectedUser}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-draws'>{t('Draws')}</Label>
            <Input
              id='lottery-draws'
              type='number'
              min='1'
              value={grantCount}
              onChange={(e) => setGrantCount(e.target.value)}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-expire-days-0-never'>
              {t('Expire Days (0 = Never)')}
            </Label>
            <Input
              id='lottery-expire-days-0-never'
              type='number'
              min='0'
              value={grantExpireDays}
              onChange={(e) => setGrantExpireDays(e.target.value)}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-note'>{t('Note')}</Label>
            <Input
              id='lottery-note'
              value={grantNote}
              onChange={(e) => setGrantNote(e.target.value)}
            />
          </div>
          <div className='flex items-end'>
            <Button
              className='w-full'
              disabled={grantMutation.isPending || !selectedUser}
              onClick={() => grantMutation.mutate()}
            >
              {t('Grant Draws')}
            </Button>
          </div>
        </CardContent>
      </Card>

      <details className='bg-card space-y-4 rounded-xl border py-4'>
        <summary className='cursor-pointer px-5 text-base font-semibold'>
          {t('Create Lazy Global Grant Batch')}
        </summary>
        <CardHeader>
          <CardDescription>
            {t(
              'Avoids mass DB writes. Eligible users automatically claim once when visiting the lottery page.'
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className='grid items-end gap-4 sm:grid-cols-2 lg:grid-cols-3'>
          <div className='space-y-1'>
            <Label htmlFor='lottery-batch-title'>{t('Batch Title')}</Label>
            <Input
              id='lottery-batch-title'
              value={batchTitle}
              onChange={(e) => setBatchTitle(e.target.value)}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-target-bucket'>{t('Target Bucket')}</Label>
            <Select
              value={batchBucket}
              onValueChange={(v) => {
                if (v === 'daily' || v === 'bonus') setBatchBucket(v)
              }}
            >
              <SelectTrigger id='lottery-target-bucket' className='w-full'>
                <SelectValue>
                  {batchBucket === 'daily'
                    ? t('Daily Bucket')
                    : t('Bonus Bucket')}
                </SelectValue>
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectItem value='bonus'>{t('Bonus Bucket')}</SelectItem>
                <SelectItem value='daily'>{t('Daily Bucket')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-draws-per-user'>
              {t('Draws per User')}
            </Label>
            <Input
              id='lottery-draws-per-user'
              type='number'
              min='1'
              value={batchCount}
              onChange={(e) => setBatchCount(e.target.value)}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-batch-expire-days-0-never'>
              {t('Batch Expire Days (0 = Never)')}
            </Label>
            <Input
              id='lottery-batch-expire-days-0-never'
              type='number'
              min='0'
              max='3650'
              value={batchExpireDays}
              onChange={(e) => setBatchExpireDays(e.target.value)}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-require-active-days-0-any'>
              {t('Require Active Days (0 = Any)')}
            </Label>
            <Input
              id='lottery-require-active-days-0-any'
              type='number'
              min='0'
              value={batchActiveDays}
              onChange={(e) => setBatchActiveDays(e.target.value)}
            />
          </div>
          <div className='space-y-1'>
            <Label htmlFor='lottery-max-claims-0-unlimited'>
              {t('Max Claims (0 = Unlimited)')}
            </Label>
            <Input
              id='lottery-max-claims-0-unlimited'
              type='number'
              min='0'
              value={batchMaxClaims}
              onChange={(e) => setBatchMaxClaims(e.target.value)}
            />
          </div>
          <div className='flex items-end justify-between gap-2 pb-1'>
            <div className='flex items-center gap-2'>
              <Switch
                id='lottery-paid-only'
                checked={batchRequireTopup}
                onCheckedChange={setBatchRequireTopup}
              />
              <Label htmlFor='lottery-paid-only'>{t('Paid Users Only')}</Label>
            </div>
            <Button
              disabled={createBatchMutation.isPending || !batchTitle.trim()}
              onClick={() => createBatchMutation.mutate()}
            >
              {t('Create Batch')}
            </Button>
          </div>
        </CardContent>
      </details>

      <Card>
        <CardHeader>
          <CardTitle className='text-base'>
            {t('Global Grant Batches')}
          </CardTitle>
        </CardHeader>
        <CardContent>{batchesBody}</CardContent>
      </Card>
    </div>
  )
}
