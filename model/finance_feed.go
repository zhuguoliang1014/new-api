package model

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// FinanceUsage contains only aggregated settlement facts. Raw request metadata,
// prompts, credentials and provider payloads must never cross this boundary.
type FinanceUsage struct {
	// Per-channel counts are aggregated from the same settled requests as the usage rows.
	ChannelRequests map[string]map[int]int `json:"channel_requests"`
	Unit            string                 `json:"unit"`
	Usage           []FinanceUsageRow      `json:"usage"`
	Grants          []FinanceGrant         `json:"grants"`
}
type FinanceUsageRow struct {
	Day          string `json:"day"`
	UserID       int    `json:"user_id"`
	Name         string `json:"name"`
	Group        string `json:"grp"`
	Subscription *int   `json:"sid"`
	Total        int64  `json:"allowance"`
	Quota        int64  `json:"quota,string"`
	Requests     int    `json:"requests"`
}
type FinanceGrant struct {
	ID           int    `json:"grant_id"`
	UserID       int    `json:"user_id"`
	Source       string `json:"source"`
	Reset        string `json:"reset"`
	Total        int64  `json:"amount_total"`
	Verified     string `json:"verified"`
	Paid         string `json:"paid"`
	Reason       string `json:"reason,omitempty"`
	PendingOrder string `json:"pending_order,omitempty"`
}

type financeUsageKey struct {
	day, group   string
	user, id     int
	total        int64
	subscription bool
}

func ReadFinanceUsage(from, to int64) (*FinanceUsage, error) {
	if !positiveFinite(common.QuotaPerUnit) || from >= to || to-from > 7*86400 {
		return nil, errors.New("invalid usage range or denomination")
	}
	data := &FinanceUsage{ChannelRequests: make(map[string]map[int]int), Unit: decimal.NewFromFloat(common.QuotaPerUnit).String(), Usage: []FinanceUsageRow{}, Grants: []FinanceGrant{}}
	rows, err := LOG_DB.Model(&Log{}).
		Select("created_at, user_id, COALESCE(channel_id, 0), COALESCE(username, ''), COALESCE("+logGroupCol+", ''), quota, CASE WHEN quota <> 0 AND other LIKE ? THEN other ELSE '' END", "%subscription%").
		Where("type = ? AND created_at >= ? AND created_at < ?", LogTypeConsume, from, to).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	positions := make(map[financeUsageKey]int)
	ids := make(map[int]bool)
	for rows.Next() {
		var log Log
		if err := rows.Scan(&log.CreatedAt, &log.UserId, &log.ChannelId, &log.Username, &log.Group, &log.Quota, &log.Other); err != nil {
			return nil, err
		}
		k := financeUsageKey{day: time.Unix(log.CreatedAt, 0).In(financeZone).Format(time.DateOnly), user: log.UserId, group: log.Group}
		if data.ChannelRequests[k.day] == nil {
			data.ChannelRequests[k.day] = make(map[int]int)
		}
		data.ChannelRequests[k.day][log.ChannelId]++
		if log.Quota < 0 {
			return nil, errors.New("unexpected negative settlement")
		}
		if log.Other != "" {
			var meta struct {
				Source string `json:"billing_source"`
				ID     int    `json:"subscription_id"`
				Total  int64  `json:"subscription_total"`
			}
			if err := common.UnmarshalJsonStr(log.Other, &meta); err != nil {
				k.subscription = true
			} else if meta.Source == "subscription" {
				k.subscription = true
				k.id = meta.ID
				k.total = meta.Total
				if k.id > 0 {
					ids[k.id] = true
				}
			}
		}
		index, ok := positions[k]
		if !ok {
			index = len(data.Usage)
			positions[k] = index
			r := FinanceUsageRow{Day: k.day, UserID: k.user, Name: log.Username, Group: k.group, Total: k.total}
			if k.subscription {
				r.Subscription = common.GetPointer(k.id)
			}
			data.Usage = append(data.Usage, r)
		}
		row := &data.Usage[index]
		if int64(log.Quota) > math.MaxInt64-row.Quota {
			return nil, errors.New("settlement sum exceeds range")
		}
		row.Quota += int64(log.Quota)
		row.Requests++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	list := make([]int, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	slices.Sort(list)
	for batch := range slices.Chunk(list, 400) {
		var grants []UserSubscription
		if err := DB.Where("id IN ?", batch).Find(&grants).Error; err != nil {
			return nil, err
		}
		for _, grant := range grants {
			fact, err := verifyFinanceGrant(DB, &grant)
			if err != nil {
				return nil, err
			}
			data.Grants = append(data.Grants, fact)
		}
	}
	return data, nil
}

// The stored Hupijiao amount, not the current price or a possibly different
// quoted amount, must corroborate the successful subscription order.
func matchesFinanceReceipt(payload string, money float64) bool {
	var receipt struct {
		TotalFee string `json:"total_fee"`
	}
	if common.UnmarshalJsonStr(payload, &receipt) != nil {
		return false
	}
	cents, err := FinanceCents(receipt.TotalFee)
	return err == nil && cents > 0 && decimal.NewFromInt(cents).Equal(decimal.NewFromFloat(money).Shift(2))
}

// The payment handler timestamps the order and creates the entitlement in the
// same transaction. An intervening second boundary requires independent evidence.
func verifyFinanceGrant(db *gorm.DB, s *UserSubscription) (FinanceGrant, error) {
	fact := FinanceGrant{ID: s.Id, UserID: s.UserId, Source: s.Source}
	if s.Source == "admin" {
		fact.Verified = "gift"
		fact.Paid = "0"
		return fact, nil
	}
	plan, err := subscriptionPlanFromSnapshot(s.PlanSnapshot, nil)
	if err == nil {
		fact.Reset = plan.QuotaResetPeriod
		fact.Total = plan.TotalAmount
	}
	if plan == nil || plan.Id != s.PlanId || plan.TotalAmount <= 0 || (fact.Reset != "" && fact.Reset != SubscriptionResetNever) {
		return fact, nil
	}
	var orders []SubscriptionOrder
	query := db.Select("money, quantity, payment_provider, complete_time, plan_snapshot, provider_payload, trade_no").
		Where("user_id = ? AND plan_id = ? AND status = ?", s.UserId, s.PlanId, common.TopUpStatusSuccess)
	if s.SubscriptionOrderId > 0 {
		query = query.Where("id = ?", s.SubscriptionOrderId)
	} else {
		query = query.Where("quantity = 1 AND complete_time BETWEEN ? AND ?", s.CreatedAt-1, s.CreatedAt)
	}
	if err := query.Limit(2).Find(&orders).Error; err != nil {
		return fact, err
	}
	if len(orders) != 1 {
		return fact, nil
	}
	o := orders[0]
	if s.SubscriptionOrderId == 0 {
		var siblings int64
		if err := db.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ? AND created_at BETWEEN ? AND ?", s.UserId, s.PlanId, o.CompleteTime, o.CompleteTime+1).Count(&siblings).Error; err != nil {
			return fact, err
		}
		if siblings != 1 {
			return fact, nil
		}
	}
	if o.Quantity < 1 || !positiveFinite(o.Money) || !slices.Contains([]string{PaymentProviderHupijiao, PaymentProviderEpay, PaymentProviderBalance}, o.PaymentProvider) {
		return fact, nil
	}
	if s.SubscriptionOrderId == 0 && s.CreatedAt != o.CompleteTime {
		quote, err := subscriptionPlanFromSnapshot(o.PlanSnapshot, nil)
		if err != nil || s.Source != PaymentProviderHupijiao || o.PaymentProvider != s.Source || s.StartTime != s.CreatedAt || plan.PurchaseUnitValueStatus != "valid" || quote.Id != plan.Id || quote.TotalAmount != plan.TotalAmount || quote.PriceCNY != o.Money || plan.PriceCNY != o.Money {
			return fact, nil
		}
		fact.Verified = "receipt_snapshot"
	} else {
		fact.Verified = "receipt"
	}
	if o.PaymentProvider == PaymentProviderHupijiao && !matchesFinanceReceipt(o.ProviderPayload, o.Money) {
		fact.Verified = ""
		fact.Reason = "provider_amount"
		// Only a legacy status query without a stored fee can be checked
		// against a statement. Conflicting original receipts stay blocked.
		var poll struct {
			Source      string `json:"source"`
			OpenOrderID string `json:"open_order_id"`
			TotalFee    string `json:"total_fee"`
		}
		if common.UnmarshalJsonStr(o.ProviderPayload, &poll) == nil && poll.Source != "" && poll.OpenOrderID != "" && poll.TotalFee == "" {
			fact.PendingOrder = o.TradeNo
		}
		return fact, nil
	}
	fact.Paid = decimal.NewFromFloat(o.Money).Div(decimal.NewFromInt(int64(o.Quantity))).String()
	return fact, nil
}

// PaymentReceipt is shared by the signed callback and the read-only replay API.
type PaymentReceipt struct {
	OrderID         string `json:"order_id"`
	ProviderTradeNo string `json:"provider_trade_no"`
	Business        string `json:"business"`
	UserID          int    `json:"user_id"`
	AmountCents     int64  `json:"amount_cents"`
	Currency        string `json:"currency"`
	WalletAmount    string `json:"wallet_amount,omitempty"`
	Method          string `json:"method"`
	PaidAt          int64  `json:"paid_at"`
	Review          bool   `json:"review,omitempty"`
}

func ReadFinancePayments(from, to int64) ([]PaymentReceipt, error) {
	if from >= to || to-from > 31*86400 {
		return nil, errors.New("invalid payment range")
	}
	out := []PaymentReceipt{}
	// Use one statement snapshot per order type. Exclude any subscription mirror,
	// even when the authoritative subscription was cancelled or paid by balance.
	for _, business := range []string{"topup", "subscription"} {
		query := DB.Model(&SubscriptionOrder{})
		fields := "id, user_id, money, trade_no, payment_method, payment_provider, complete_time"
		if business == "subscription" {
			fields += ", provider_payload"
		}
		if business == "topup" {
			mirrored := DB.Model(&SubscriptionOrder{}).Select("trade_no").Where("trade_no IS NOT NULL")
			query = DB.Model(&TopUp{}).Where("trade_no NOT IN (?)", mirrored)
		}
		var orders []SubscriptionOrder
		if err := query.Select(fields).Where("status = ? AND complete_time >= ? AND complete_time < ? AND money > 0", common.TopUpStatusSuccess, from, to).Order("complete_time DESC, id DESC").Scan(&orders).Error; err != nil {
			return nil, err
		}
		for _, order := range orders {
			if order.PaymentMethod == PaymentMethodBalance || order.PaymentProvider == PaymentProviderBalance || order.PaymentProvider == "telegram_access" {
				continue
			}
			p := PaymentReceipt{OrderID: order.TradeNo, ProviderTradeNo: order.TradeNo, Business: business, UserID: order.UserId, Method: order.PaymentMethod, PaidAt: order.CompleteTime, Currency: inferPaymentCurrency(order.PaymentMethod, order.PaymentProvider)}
			if business == "subscription" && order.PaymentProvider == PaymentProviderHupijiao && !matchesFinanceReceipt(order.ProviderPayload, order.Money) {
				p.Review = true
			}
			if order.PaymentProvider == PaymentProviderChainUSDT && business == "topup" {
				var receipts []financeChainReceipt
				if err := DB.Where("top_up_id = ? AND disposition = ?", order.Id, "credited").Limit(2).Find(&receipts).Error; err != nil {
					return nil, err
				}
				if len(receipts) == 1 {
					p.WalletAmount = receipts[0].Amount
					p.ProviderTradeNo = receipts[0].TxHash
				}
			} else {
				cents, err := FinanceCents(strconv.FormatFloat(order.Money, 'f', -1, 64))
				if err == nil {
					p.AmountCents = cents
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}
