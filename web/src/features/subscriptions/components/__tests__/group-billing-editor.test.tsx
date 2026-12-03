import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { t } from 'i18next'
import { expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import {
  createFormValuesToPayload,
  getPlanCreateFormSchema,
  PLAN_CREATE_FORM_DEFAULTS,
  planToCreateFormValues,
  planToFormValues,
  formValuesToPlanPayload,
} from '../../lib'
import { changeSubscriptionGroups } from '../../lib/group-billing'
import { subscriptionPlanSchema, type SubscriptionPlan } from '../../types'
import { SubscriptionCreateDrawer } from '../subscription-create-drawer'
import { SubscriptionsProvider } from '../subscriptions-provider'

function makePlan(overrides: Partial<SubscriptionPlan> = {}) {
  return subscriptionPlanSchema.parse({
    ...createFormValuesToPayload(
      {
        ...PLAN_CREATE_FORM_DEFAULTS,
        title: 'Shared quota',
        price_cny: 100,
        price_amount: 400,
        allowed_groups: ['ordinary'],
        billing_ratio: 0.75,
      },
      500000
    ).plan,
    id: 5,
    ...overrides,
  })
}
function renderEditor(plan: SubscriptionPlan, groupsFail = false) {
  const groups = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: ['ordinary', 'new.group', 'third'] },
  })
  if (groupsFail) groups.mockRejectedValue(new Error('offline'))
  const save = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SubscriptionsProvider>
        <SubscriptionCreateDrawer
          open
          onOpenChange={() => {}}
          currentRow={{ plan }}
        />
      </SubscriptionsProvider>
    </QueryClientProvider>
  )
  return save
}

test('a new relation defaults to wallet pricing, retains a legacy fixed rule, and saves mixed modes', async () => {
  const save = renderEditor(makePlan())
  const user = userEvent.setup()
  expect(
    screen.getByRole('combobox', { name: 'Charging for ordinary' })
  ).toHaveValue('plan')
  expect(
    screen.getByText('At a model list price of $1, deduct $0.75 from the plan.')
  ).toBeVisible()
  expect(
    screen.queryByRole('combobox', { name: 'Select subscription groups' })
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Add group' }))
  await user.click(
    screen.getByRole('combobox', { name: 'Choose a group to add' })
  )
  await user.click(await screen.findByRole('option', { name: 'new.group' }))
  const dynamic = screen.getByRole('combobox', {
    name: 'Charging for new.group',
  })
  expect(dynamic).toHaveValue('wallet')
  expect(
    screen.getByText(
      'Use the user’s wallet price, including any special rate, and deduct from the plan quota.'
    )
  ).toBeVisible()
  expect(
    screen.getByText('A wallet charge worth ¥1 uses about $4 in plan quota.')
  ).toBeVisible()
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Charging for ordinary' }),
    'plan'
  )
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      '/api/subscription/admin/plans/5',
      expect.objectContaining({
        plan: expect.objectContaining({
          allowed_groups: ['ordinary', 'new.group'],
          group_billing_rules: { ordinary: 'plan', 'new.group': 'wallet' },
          billing_ratio: 0.75,
          total_amount: 200000000,
        }),
      })
    )
  )
})

test('one list owns the selected groups and each row labels its quota deduction control', () => {
  renderEditor(
    makePlan({
      allowed_groups: ['ordinary', 'new.group'],
      group_billing_rules: { 'new.group': 'wallet' },
    })
  )
  expect(
    screen.queryByRole('combobox', { name: 'Select subscription groups' })
  ).not.toBeInTheDocument()
  expect(screen.getByText('2 groups added')).toBeVisible()
  for (const group of ['ordinary', 'new.group']) {
    const row = screen.getByRole('region', { name: group })
    expect(within(row).getByText('Quota deduction')).toBeVisible()
    const selector = within(row).getByRole('combobox', {
      name: `Charging for ${group}`,
    })
    expect(selector).toHaveAccessibleDescription()
    expect(
      within(row).getByRole('button', { name: `Remove ${group}` })
    ).toBeVisible()
  }
})

test('removing a group removes only its rule and returns focus to an available action', async () => {
  const save = renderEditor(
    makePlan({
      allowed_groups: ['ordinary', 'new.group'],
      group_billing_rules: { ordinary: 'plan', 'new.group': 'wallet' },
    })
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Remove new.group' }))
  expect(
    screen.queryByRole('region', { name: 'new.group' })
  ).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Add group' })).toHaveFocus()
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      '/api/subscription/admin/plans/5',
      expect.objectContaining({
        plan: expect.objectContaining({
          allowed_groups: ['ordinary'],
          group_billing_rules: { ordinary: 'plan' },
        }),
      })
    )
  )
})

test('adding offers only unselected groups and can be cancelled without changing rules', async () => {
  const save = renderEditor(makePlan())
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Add group' }))
  const picker = screen.getByRole('combobox', { name: 'Choose a group to add' })
  await user.click(picker)
  expect(
    screen.queryByRole('option', { name: 'ordinary' })
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Cancel adding group' }))
  expect(picker).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      '/api/subscription/admin/plans/5',
      expect.objectContaining({
        plan: expect.objectContaining({
          allowed_groups: ['ordinary'],
          group_billing_rules: {},
        }),
      })
    )
  )
})

test('removing the last group shows validation and permits adding one back', async () => {
  const save = renderEditor(makePlan())
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Remove ordinary' }))
  expect(screen.getByText('No subscription groups added')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  expect(
    await screen.findByText('Select at least one subscription group')
  ).toBeVisible()
  expect(save).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Add group' }))
  await user.click(
    screen.getByRole('combobox', { name: 'Choose a group to add' })
  )
  await user.click(await screen.findByRole('option', { name: 'ordinary' }))
  expect(
    screen.getByRole('combobox', { name: 'Charging for ordinary' })
  ).toHaveValue('wallet')
})

test('all configured groups stay in the single list and cannot be added twice', async () => {
  renderEditor(makePlan({ allowed_groups: ['ordinary', 'new.group', 'third'] }))
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Add group' }))
  expect(
    screen.getByText('All available groups have been added.')
  ).toBeVisible()
  expect(
    screen.queryByRole('combobox', { name: 'Choose a group to add' })
  ).not.toBeInTheDocument()
  expect(screen.getAllByRole('region')).toHaveLength(3)
})

test('keyboard users can open the group picker and add a group without submitting', async () => {
  const save = renderEditor(makePlan())
  const user = userEvent.setup()
  await waitFor(() =>
    expect(screen.getByRole('textbox', { name: 'Plan Title' })).toHaveFocus()
  )
  const add = screen.getByRole('button', { name: 'Add group' })
  add.focus()
  await user.keyboard('{Enter}')
  expect(
    screen.getByRole('combobox', { name: 'Choose a group to add' })
  ).toHaveFocus()
  await user.type(
    screen.getByRole('combobox', { name: 'Choose a group to add' }),
    'third'
  )
  await user.keyboard('{ArrowDown}{Enter}')
  expect(screen.getByRole('region', { name: 'third' })).toBeVisible()
  expect(add).toHaveFocus()
  expect(save).not.toHaveBeenCalled()
})

test('editing a legacy plan does not add wallet rules or rewrite its exact quota and payment settings', async () => {
  const plan = makePlan({
    total_amount: 200000001,
    stripe_price_id: 'price_original',
    allow_balance_pay: false,
    group_billing_rules: null,
  })
  const save = renderEditor(plan)
  await userEvent.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      '/api/subscription/admin/plans/5',
      expect.objectContaining({
        plan: expect.objectContaining({
          group_billing_rules: {},
          total_amount: 200000001,
          stripe_price_id: 'price_original',
          allow_balance_pay: false,
        }),
      })
    )
  )
})

test('removed groups lose only their own rules and both form conversions keep the sparse map', () => {
  const plan = makePlan({
    allowed_groups: ['ordinary', 'new.group'],
    group_billing_rules: { 'new.group': 'wallet' },
  })
  const values = planToCreateFormValues(plan)
  expect(values.group_billing_rules).toEqual({ 'new.group': 'wallet' })
  expect(
    createFormValuesToPayload(
      { ...values, allowed_groups: ['ordinary'] },
      500000,
      plan
    ).plan.group_billing_rules
  ).toEqual({})
  expect(
    formValuesToPlanPayload(planToFormValues(plan)).plan.group_billing_rules
  ).toEqual({ 'new.group': 'wallet' })
  expect(
    changeSubscriptionGroups(['ordinary'], ['ordinary', 'third'], {})
  ).toEqual({ third: 'wallet' })
})

test('a validation error in collapsed sales dates opens the correct section', async () => {
  const save = renderEditor(makePlan({ starts_at: 200, expires_at: 100 }))
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: /Sales & inventory/ }))
  expect(screen.queryByText('Sale End Time')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  expect(
    await screen.findByText('Sale end time must be later than start time')
  ).toBeVisible()
  expect(screen.getByText('Sale End Time')).toBeVisible()
  expect(save).not.toHaveBeenCalled()
})

test('wallet pricing rejects unlimited or resetting quota with a visible relation error', () => {
  const values = planToCreateFormValues(
    makePlan({ group_billing_rules: { ordinary: 'wallet' } })
  )
  for (const invalid of [
    { price_amount: 0 },
    { quota_reset_period: 'monthly' },
  ]) {
    const result = getPlanCreateFormSchema(t).safeParse({
      ...values,
      ...invalid,
    })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ path: ['group_billing_rules'] }),
        ])
      )
    }
  }
})

test('group loading failure keeps current relations available and offers retry', async () => {
  renderEditor(makePlan({ allowed_groups: ['retired.group'] }), true)
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Could not load groups. Existing selections are preserved.'
  )
  expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
  expect(
    screen.getByRole('combobox', { name: 'Charging for retired.group' })
  ).toHaveValue('plan')
})

test('wallet quota validation uses preserved entitlement, not the legacy payment field', () => {
  const plan = makePlan({
    price_amount: 0,
    total_amount: 200000000,
    group_billing_rules: { ordinary: 'wallet' },
  })
  const values = planToCreateFormValues(plan)
  expect(getPlanCreateFormSchema(t, plan).safeParse(values).success).toBe(true)
  const unlimited = { ...plan, total_amount: 0, price_amount: 400 }
  expect(
    getPlanCreateFormSchema(t, unlimited).safeParse(
      planToCreateFormValues(unlimited)
    ).success
  ).toBe(false)
})

test('default duration is summarized and can be changed without opening advanced settings', async () => {
  const save = renderEditor(makePlan())
  const user = userEvent.setup()
  expect(screen.getByText('1 months')).toBeVisible()
  expect(
    screen.queryByRole('spinbutton', { name: 'Duration Value' })
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Edit Plan validity' }))
  const duration = screen.getByRole('spinbutton', { name: 'Duration Value' })
  await user.clear(duration)
  await user.type(duration, '3')
  await user.click(screen.getByRole('button', { name: 'Edit Plan validity' }))
  expect(screen.getByText('3 months')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      '/api/subscription/admin/plans/5',
      expect.objectContaining({
        plan: expect.objectContaining({ duration_value: 3 }),
      })
    )
  )
})

test('a collapsed invalid duration reveals its control on submit', async () => {
  const save = renderEditor(
    makePlan({ duration_unit: 'custom', custom_seconds: 0 })
  )
  await userEvent.click(screen.getByRole('button', { name: 'Save changes' }))
  expect(
    await screen.findByRole('spinbutton', { name: 'Custom Seconds' })
  ).toBeVisible()
  expect(screen.getByText('Please enter a positive duration')).toBeVisible()
  expect(save).not.toHaveBeenCalled()
})

test('advanced payment controls edit product IDs, balance options and downgrade without changing existing quota', async () => {
  const save = renderEditor(
    makePlan({
      stripe_price_id: 'price_old',
      creem_product_id: 'prod_old',
      waffo_pancake_product_id: 'pancake_old',
      allow_balance_pay: false,
      allow_wallet_overflow: true,
      downgrade_group: 'ordinary',
      total_amount: 200000001,
    })
  )
  const user = userEvent.setup()
  expect(
    screen.queryByRole('textbox', { name: 'Stripe Price ID' })
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: /Advanced Settings/ }))
  for (const [label, expected, next] of [
    ['Stripe Price ID', 'price_old', 'price_new'],
    ['Creem Product ID', 'prod_old', 'prod_new'],
    ['Waffo Pancake Product ID', 'pancake_old', 'pancake_new'],
  ]) {
    const input = screen.getByRole('textbox', { name: label })
    expect(input).toHaveValue(expected)
    await user.clear(input)
    await user.type(input, next)
  }
  const balance = screen.getByRole('switch', {
    name: 'Allow balance redemption',
  })
  const overflow = screen.getByRole('switch', {
    name: 'Allow wallet balance after quota used up',
  })
  expect(balance).not.toBeChecked()
  expect(overflow).toBeChecked()
  await user.click(balance)
  await user.click(overflow)
  const downgrade = screen.getByRole('combobox', { name: 'Downgrade Group' })
  expect(downgrade).toHaveValue('ordinary')
  await user.click(downgrade)
  await user.click(await screen.findByRole('option', { name: 'third' }))
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      '/api/subscription/admin/plans/5',
      expect.objectContaining({
        plan: expect.objectContaining({
          stripe_price_id: 'price_new',
          creem_product_id: 'prod_new',
          waffo_pancake_product_id: 'pancake_new',
          allow_balance_pay: true,
          allow_wallet_overflow: false,
          downgrade_group: 'third',
          total_amount: 200000001,
          billing_ratio: 0.75,
        }),
      })
    )
  )
})
