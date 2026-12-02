package model

import (
	"errors"
	"math"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	SubscriptionGroupBillingPlan   = "plan"
	SubscriptionGroupBillingWallet = "wallet"
)

// A replay cannot acquire new group pricing from an explicitly extended receipt.
// Older reservations did not persist a group-rate map; pin those to the group
// being replayed and refuse wallet pricing they never froze.
func subscriptionReservationGroups(plan *SubscriptionPlan, record *SubscriptionPreConsumeRecord, group string) ([]string, error) {
	if record.GroupRates == nil {
		if plan.GroupBillingRules[group] == SubscriptionGroupBillingWallet {
			return nil, errors.New("subscription reservation has no frozen wallet group price")
		}
		return []string{group}, nil
	}
	if _, ok := record.GroupRates[group]; !ok {
		return nil, errors.New("subscription reservation has no frozen price for selected group")
	}
	groups := make([]string, 0, len(record.GroupRates))
	for _, allowed := range plan.EffectiveAllowedGroups() {
		if _, ok := record.GroupRates[allowed]; ok {
			groups = append(groups, allowed)
		}
	}
	return groups, nil
}

// ValidateGroupBillingRules validates the relation, not a particular group name.
// Missing entries retain the original subscription billing semantics.
func (p *SubscriptionPlan) ValidateGroupBillingRules() error {
	for group, rule := range p.GroupBillingRules {
		if !slices.Contains(p.EffectiveAllowedGroups(), group) {
			return common.NewMessage("Billing rule group must be an allowed subscription group")
		}
		if rule != SubscriptionGroupBillingPlan && rule != SubscriptionGroupBillingWallet {
			return common.NewMessage("Invalid subscription group billing rule")
		}
		if rule == SubscriptionGroupBillingWallet {
			if _, status := p.cnyUnitValue(); status != "valid" {
				return common.NewMessage("Wallet pricing requires a paid fixed quota subscription without resets")
			}
		}
	}
	return nil
}

// Do not accept money for wallet-priced entitlements that cannot be valued.
// Old plan-only checkouts and administrative gifts retain their prior behavior.
func (p *SubscriptionPlan) validatePurchaseGroupPricing() error {
	for _, rule := range p.GroupBillingRules {
		if rule == SubscriptionGroupBillingWallet && (p.PurchaseUnitValueStatus != "valid" || p.PurchaseUnitValue == nil || !positiveFinite(*p.PurchaseUnitValue)) {
			return common.NewMessage("This payment method cannot purchase a subscription with wallet-priced groups")
		}
	}
	return nil
}

// cnyUnitValue uses the original issued quota and the already discounted quote.
// BillingRatio is deliberately excluded: it prices usage, not purchased units.
func (p *SubscriptionPlan) cnyUnitValue() (float64, string) {
	if !positiveFinite(p.PriceCNY) {
		return 0, "invalid_price"
	}
	if p.TotalAmount <= 0 {
		return 0, "unlimited"
	}
	if NormalizeResetPeriod(p.QuotaResetPeriod) != SubscriptionResetNever {
		return 0, "reset"
	}
	if !positiveFinite(common.QuotaPerUnit) {
		return 0, "invalid_quota_unit"
	}
	value, _ := decimal.NewFromFloat(p.PriceCNY).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Div(decimal.NewFromInt(p.TotalAmount)).Float64()
	if !positiveFinite(value) {
		return 0, "invalid_value"
	}
	return value, "valid"
}

// Only CNY payment quotes establish CNY value. Catalog PriceCNY is not proof
// that a Stripe, Creem or wallet-denominated purchase paid that CNY amount.
func (p *SubscriptionPlan) freezePurchaseUnitValue(provider string, money float64) {
	p.PurchaseUnitValue = nil
	p.PurchaseBalanceUnitPrice = nil
	p.PurchaseUnitValueStatus = "unsupported_currency"
	if !positiveFinite(money) {
		p.PurchaseUnitValueStatus = "free"
		return
	}
	if provider == PaymentProviderBalance {
		quote := *p
		quote.PriceCNY = money // wallet units are already in the charging denomination
		value, status := quote.cnyUnitValue()
		p.PurchaseUnitValueStatus = status
		if status == "valid" {
			value, _ = decimal.NewFromFloat(money).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Ceil().Div(decimal.NewFromInt(p.TotalAmount)).Float64()
			p.PurchaseUnitValue = &value
			p.PurchaseBalanceUnitPrice = common.GetPointer(1.0)
		}
		return
	}
	if provider != PaymentProviderEpay && provider != PaymentProviderHupijiao {
		return
	}
	if money != p.PriceCNY {
		p.PurchaseUnitValueStatus = "invalid_price"
		return
	}
	value, status := p.cnyUnitValue()
	balancePrice := operation_setting.Price
	if provider == PaymentProviderHupijiao {
		balancePrice = setting.HupijiaoPrice
	}
	if !positiveFinite(balancePrice) {
		status = "invalid_balance_unit_price"
	}
	p.PurchaseUnitValueStatus = status
	if status == "valid" {
		p.PurchaseUnitValue = &value
		p.PurchaseBalanceUnitPrice = &balancePrice
	}
}

// Never derive value from the live catalog, remaining quota or AmountTotal.
// Legacy CNY receipts are usable only when their stored snapshot/source proves
// the denomination. Generic historical orders do not record that evidence.
func (s *UserSubscription) purchasedUnitValue(databases ...*gorm.DB) (float64, string) {
	if s.Source != "order" && s.Source != "hupijiao" && s.Source != PaymentMethodBalance {
		return 0, "gift"
	}
	plan, err := subscriptionPlanFromSnapshot(s.PlanSnapshot, nil)
	if err != nil {
		return 0, "missing"
	}
	if plan.PurchaseUnitValueStatus != "" {
		if plan.PurchaseUnitValueStatus == "valid" {
			if plan.PurchaseUnitValue == nil || !positiveFinite(*plan.PurchaseUnitValue) {
				return 0, "invalid_value"
			}
			return *plan.PurchaseUnitValue, "valid"
		}
		return 0, plan.PurchaseUnitValueStatus
	}
	if s.Source == "hupijiao" || plan.Currency == "CNY" {
		return plan.cnyUnitValue()
	}
	db := DB
	if len(databases) > 0 {
		db = databases[0]
	}
	if db == nil {
		return 0, "missing"
	}
	// Old generic "order" sources do not encode payment currency. Require one
	// unambiguous successful receipt and its own purchased quote, never catalog data.
	var orders []SubscriptionOrder
	if err := db.Where("user_id = ? AND plan_id = ? AND complete_time = ? AND status = ?", s.UserId, s.PlanId, s.CreatedAt, common.TopUpStatusSuccess).Limit(2).Find(&orders).Error; err != nil || len(orders) != 1 {
		return 0, "missing_receipt"
	}
	var siblings int64
	if err := db.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ? AND created_at = ?", s.UserId, s.PlanId, s.CreatedAt).Count(&siblings).Error; err != nil || siblings != 1 {
		return 0, "ambiguous_receipt"
	}
	order := orders[0]
	quote, err := subscriptionPlanFromSnapshot(order.PlanSnapshot, nil)
	if err != nil || quote.TotalAmount != plan.TotalAmount {
		return 0, "missing"
	}
	if order.PaymentProvider == PaymentProviderBalance && s.Source == PaymentMethodBalance {
		if order.Money != quote.PriceAmount || !positiveFinite(order.Money) {
			return 0, "invalid_price"
		}
		quote.PriceCNY = order.Money
		return quote.cnyUnitValue()
	}
	if order.PaymentProvider != PaymentProviderEpay && order.PaymentProvider != PaymentProviderHupijiao {
		return 0, "unsupported_currency"
	}
	if order.Money != quote.PriceCNY || quote.PriceCNY != plan.PriceCNY {
		return 0, "invalid_price"
	}
	return quote.cnyUnitValue()
}

func (p *SubscriptionPlan) subscriptionGroupRate(sub *UserSubscription, group string, walletRatio float64, db *gorm.DB) (float64, bool, error) {
	rule := p.GroupBillingRules[group]
	if rule == SubscriptionGroupBillingWallet {
		value, status := sub.purchasedUnitValue(db)
		if status != "valid" {
			return 0, false, errors.New("subscription purchase unit value unavailable: " + status)
		}
		if walletRatio < 0 || math.IsNaN(walletRatio) || math.IsInf(walletRatio, 0) {
			return 0, false, errors.New("wallet group ratio must be finite and non-negative")
		}
		balancePrice := 1.0 // historical receipts follow the site's 1:1 balance contract
		if p.PurchaseBalanceUnitPrice != nil {
			balancePrice = *p.PurchaseBalanceUnitPrice
		}
		if !positiveFinite(balancePrice) {
			return 0, false, errors.New("invalid subscription balance unit price")
		}
		ratio, _ := decimal.NewFromFloat(walletRatio).Mul(decimal.NewFromFloat(balancePrice)).Div(decimal.NewFromFloat(value)).Float64()
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
			return 0, false, errors.New("invalid subscription wallet billing ratio")
		}
		return ratio, true, nil
	}
	if rule != "" && rule != SubscriptionGroupBillingPlan {
		return 0, false, errors.New("invalid subscription group billing rule")
	}
	if rule == SubscriptionGroupBillingPlan || p.UsesPlanBillingRatio() {
		ratio, err := p.EffectiveBillingRatio()
		return ratio, true, err
	}
	return 0, false, nil
}

// SubscriptionPricingContext contains the price resolved before reservation;
// it must not be reconstructed from a rounded wallet quota (especially zero).
type SubscriptionPricingContext struct {
	UserGroup        string
	WalletGroupRatio float64
}
