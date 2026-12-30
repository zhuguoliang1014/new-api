import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useState } from 'react'
import { useForm, type FieldErrors, type Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  SideDrawerSectionHeader,
  sideDrawerContentClassName,
  sideDrawerHeaderClassName,
  sideDrawerFormClassName,
  sideDrawerFooterClassName,
} from '@/components/drawer-layout'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { createPlan, getGroups, updatePlan } from '../api'
import {
  getPlanCreateFormSchema,
  PLAN_CREATE_FORM_DEFAULTS,
  planToCreateFormValues,
  createFormValuesToPayload,
  type PlanCreateFormValues,
} from '../lib'
import type { PlanRecord } from '../types'
import { PlanAdvancedFields } from './plan-advanced-fields'
import { PlanDurationFields } from './plan-duration-fields'
import { PlanFormDisclosure } from './plan-form-disclosure'
import { PlanFreezeCardsField } from './plan-freeze-cards-field'
import { PlanGroupFields } from './plan-group-fields'
import { PlanLotteryDrawsField } from './plan-lottery-draws-field'
import { PlanPricingFields } from './plan-pricing-fields'
import { PlanPromotionFields } from './plan-promotion-fields'
import { PlanSalesFields } from './plan-sales-fields'
import { useSubscriptions } from './subscriptions-provider'

const NEW_MONTHLY_PLAN: PlanCreateFormValues = {
  ...PLAN_CREATE_FORM_DEFAULTS,
  enabled: false,
  pricing_ratio: 0.29,
  minimum_effective_ratio: 0.18,
}

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: PlanRecord
}

type OptionalSection = 'promotion' | 'sales' | 'advanced' | 'duration'
const PROMOTION_FIELDS = new Set([
  'discount_rate',
  'discount_starts_at',
  'discount_ends_at',
])
const SALES_FIELDS = new Set([
  'limited_sale',
  'sales_limit',
  'max_purchase_per_user',
  'starts_at',
  'expires_at',
])
const DURATION_FIELDS = new Set([
  'duration_unit',
  'duration_value',
  'custom_seconds',
])
const PRIMARY_FIELDS = new Set([
  'title',
  'price_cny',
  'price_amount',
  'pricing_ratio',
  'allowed_groups',
  'group_billing_rules',
  'duration_unit',
  'duration_value',
  'custom_seconds',
  'enabled',
])

export function SubscriptionCreateDrawer(props: Props) {
  const { t } = useTranslation()
  const isEdit = !!props.currentRow?.plan?.id
  const { triggerRefresh } = useSubscriptions()
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [sections, setSections] = useState<OptionalSection[]>([])
  const [groupOptions, setGroupOptions] = useState<string[]>([])
  const [groupsFailed, setGroupsFailed] = useState(false)
  const [groupLoadAttempt, setGroupLoadAttempt] = useState(0)
  const quotaPerUnit = useSystemConfigStore(
    (s) => s.config.currency.quotaPerUnit || 500000
  )
  const form = useForm<PlanCreateFormValues>({
    resolver: zodResolver(
      getPlanCreateFormSchema(t, props.currentRow?.plan)
    ) as unknown as Resolver<PlanCreateFormValues>,
    defaultValues: NEW_MONTHLY_PLAN,
  })

  useEffect(() => {
    if (!props.open) return
    const plan = props.currentRow?.plan
    form.reset(
      plan ? planToCreateFormValues(plan, quotaPerUnit) : NEW_MONTHLY_PLAN
    )
    const initial: OptionalSection[] = []
    if (plan?.discount_rate != null && plan.discount_rate < 1) {
      initial.push('promotion')
    }
    if (
      plan?.limited_sale ||
      plan?.sales_limit ||
      plan?.max_purchase_per_user ||
      plan?.starts_at ||
      plan?.expires_at
    ) {
      initial.push('sales')
    }
    setSections(initial)
  }, [props.open, props.currentRow, form, quotaPerUnit])

  useEffect(() => {
    if (!props.open) return
    let active = true
    setGroupsFailed(false)
    setGroupOptions([])
    getGroups()
      .then((res) => {
        const response = requireServerSuccess(res)
        if (active) setGroupOptions(response.data || [])
      })
      .catch(() => {
        if (active) setGroupsFailed(true)
      })
    return () => {
      active = false
    }
  }, [props.open, groupLoadAttempt])

  const quotaInput = form.watch('price_amount')
  const pricingQuotaUSD =
    props.currentRow?.plan &&
    Number(quotaInput) === props.currentRow.plan.price_amount
      ? props.currentRow.plan.total_amount / quotaPerUnit
      : Number(quotaInput || 0)

  const changeSection = (section: OptionalSection, open: boolean) => {
    setSections((current) =>
      open
        ? [...new Set([...current, section])]
        : current.filter((value) => value !== section)
    )
  }

  const onSubmit = async (values: PlanCreateFormValues) => {
    setIsSubmitting(true)
    try {
      const payload = createFormValuesToPayload(
        values,
        quotaPerUnit,
        props.currentRow?.plan
      )
      if (isEdit && props.currentRow?.plan?.id) {
        requireServerSuccess(
          await updatePlan(props.currentRow.plan.id, payload)
        )
      } else {
        requireServerSuccess(await createPlan(payload))
      }
      toast.success(isEdit ? t('Update succeeded') : t('Create succeeded'))
      props.onOpenChange(false)
      triggerRefresh()
    } catch (error) {
      handleServerError(error, t('Request failed'))
    } finally {
      setIsSubmitting(false)
    }
  }

  const onInvalid = (errors: FieldErrors<PlanCreateFormValues>) => {
    const reveal = new Set<OptionalSection>()
    for (const field of Object.keys(errors)) {
      if (DURATION_FIELDS.has(field)) reveal.add('duration')
      else if (PROMOTION_FIELDS.has(field)) reveal.add('promotion')
      else if (SALES_FIELDS.has(field)) reveal.add('sales')
      else if (!PRIMARY_FIELDS.has(field)) reveal.add('advanced')
    }
    setSections((current) => [...new Set([...current, ...reveal])])
  }

  return (
    <Sheet
      open={props.open}
      onOpenChange={(open) => {
        props.onOpenChange(open)
        if (!open) form.reset()
      }}
    >
      <SheetContent className={sideDrawerContentClassName('sm:max-w-[720px]')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>
            {isEdit ? t('Update plan info') : t('Create new subscription plan')}
          </SheetTitle>
          <SheetDescription>
            {isEdit
              ? t(
                  'Update future purchases. Existing subscriptions keep their original terms.'
                )
              : t(
                  'Set a name, price and quota, then choose how each group charges.'
                )}
          </SheetDescription>
        </SheetHeader>
        <Form {...form}>
          <form
            id='subscription-create-form'
            noValidate
            onSubmit={form.handleSubmit(onSubmit, onInvalid)}
            className={sideDrawerFormClassName()}
          >
            <SideDrawerSection>
              <SideDrawerSectionHeader title={t('Plan essentials')} />
              <FormField
                control={form.control}
                name='title'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Plan Title')}</FormLabel>
                    <FormControl>
                      <Input {...field} placeholder={t('e.g. Basic Plan')} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <PlanPricingFields
                key={`${props.open}-${props.currentRow?.plan.id ?? 'new'}`}
                quotaUSD={pricingQuotaUSD}
                initialAutomatic={
                  !isEdit ||
                  props.currentRow?.plan.minimum_effective_ratio != null
                }
              />
              <PlanDurationFields
                open={sections.includes('duration')}
                onOpenChange={(open) => changeSection('duration', open)}
              />
            </SideDrawerSection>
            <SideDrawerSection>
              <SideDrawerSectionHeader
                title={t('Groups & charging')}
                description={t(
                  'Choose which groups share this quota and how each one charges.'
                )}
              />
              <PlanGroupFields
                groupOptions={groupOptions}
                quotaUSD={pricingQuotaUSD}
              />
              {groupsFailed && (
                <div
                  className='text-destructive flex items-center justify-between gap-3 text-xs'
                  role='alert'
                >
                  <span>
                    {t(
                      'Could not load groups. Existing selections are preserved.'
                    )}
                  </span>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() =>
                      setGroupLoadAttempt((attempt) => attempt + 1)
                    }
                  >
                    {t('Retry')}
                  </Button>
                </div>
              )}
            </SideDrawerSection>
            <div className='space-y-3'>
              <PlanFormDisclosure
                title={t('Scheduled price discount')}
                description={t(
                  'Optional. Change the selling price for a limited time; included quota stays the same.'
                )}
                open={sections.includes('promotion')}
                onOpenChange={(open) => changeSection('promotion', open)}
              >
                <PlanPromotionFields
                  compact
                  hideHeading
                  quotaUSD={pricingQuotaUSD}
                  priceCNY={Number(form.watch('price_cny') || 0)}
                  billingRatio={Number(form.watch('billing_ratio') ?? 1)}
                />
              </PlanFormDisclosure>
              <PlanFormDisclosure
                title={t('Sales & inventory')}
                description={t(
                  'Default: unlimited stock, no purchase limit or sale dates.'
                )}
                open={sections.includes('sales')}
                onOpenChange={(open) => changeSection('sales', open)}
              >
                <PlanSalesFields />
              </PlanFormDisclosure>
              <PlanFormDisclosure
                title={t('Advanced Settings')}
                description={t(
                  'Subtitle, freeze cards, quota resets, billing multiplier and other settings.'
                )}
                open={sections.includes('advanced')}
                onOpenChange={(open) => changeSection('advanced', open)}
              >
                <FormField
                  control={form.control}
                  name='subtitle'
                  render={({ field }) => (
                    <FormItem className='mb-4'>
                      <FormLabel>{t('Plan Subtitle')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('e.g. Suitable for light usage')}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <div className='space-y-4'>
                  <PlanFreezeCardsField />
                  <PlanLotteryDrawsField />
                </div>
                <PlanAdvancedFields groupOptions={groupOptions} />
              </PlanFormDisclosure>
            </div>
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <FormItem className='bg-muted/30 flex items-center justify-between gap-4 rounded-lg border px-4 py-3'>
                  <div>
                    <FormLabel>{t('Publish plan')}</FormLabel>
                    <FormDescription>
                      {t(
                        'When off, this plan is visible to administrators only.'
                      )}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </form>
        </Form>
        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose render={<Button variant='outline' />}>
            {t('Close')}
          </SheetClose>
          <Button
            form='subscription-create-form'
            type='submit'
            disabled={isSubmitting}
          >
            {isSubmitting ? t('Saving...') : t('Save changes')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
