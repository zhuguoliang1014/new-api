package model

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type TopUp struct {
	// BonusCents is the additional USD credit frozen at fiat checkout. Amount
	// retains its provider-specific principal unit. USDT has its own snapshot.
	BonusCents                int64   `json:"bonus_cents,omitempty" gorm:"type:bigint;not null;default:0"`
	PaymentReceivedAfterClose int64   `json:"-" gorm:"type:bigint;not null;default:0"`
	ReferralUserId            int     `json:"-" gorm:"default:0"`
	ReferralQuota             int     `json:"-" gorm:"type:bigint;default:0"`
	ReferralPercent           float64 `json:"-" gorm:"default:0"`
	Id                        int     `json:"id"`
	UserId                    int     `json:"user_id" gorm:"index"`
	Amount                    int64   `json:"amount"`
	Money                     float64 `json:"money"`
	TradeNo                   string  `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	OpenOrderId               string  `json:"open_order_id" gorm:"type:varchar(100);default:''"`
	PayUrl                    string  `json:"-" gorm:"type:text"`
	QrcodeUrl                 string  `json:"-" gorm:"type:text"`
	PaymentMethod             string  `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider           string  `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	CreateTime                int64   `json:"create_time"`
	CompleteTime              int64   `json:"complete_time"`
	Status                    string  `json:"status"`
}

type TopUpRecord struct {
	BonusUSD         float64 `json:"bonus_usd,omitempty"`
	PaymentException bool    `json:"payment_exception"`
	Id               int     `json:"id"`
	UserId           int     `json:"user_id"`
	Username         string  `json:"username"`
	Amount           float64 `json:"amount"`
	Money            float64 `json:"money"`
	TradeNo          string  `json:"trade_no"`
	OpenOrderId      string  `json:"open_order_id"`
	PaymentMethod    string  `json:"payment_method"`
	PaymentProvider  string  `json:"payment_provider"`
	CreateTime       int64   `json:"create_time"`
	CompleteTime     int64   `json:"complete_time"`
	Status           string  `json:"status"`

	OrderType       string `json:"order_type"`
	OrderTitle      string `json:"order_title"`
	PaymentCurrency string `json:"payment_currency"`

	// Amount is the whole order's quota in USD. A zero unit amount means
	// unlimited quota, while a missing one means the plan is unavailable.
	SubscriptionQuantity   int      `json:"subscription_quantity,omitempty"`
	SubscriptionUnitAmount *float64 `json:"subscription_unit_amount,omitempty"`

	ChainBonusUSD       float64 `json:"chain_bonus_usd,omitempty"`
	ChainAmountCNY      float64 `json:"chain_amount_cny,omitempty"`
	ChainReviewRequired bool    `json:"chain_review_required,omitempty"`
	ChainTxHash         string  `json:"chain_tx_hash,omitempty"`
	ChainNetwork        string  `json:"chain_network,omitempty"`
	ChainAsset          string  `json:"chain_asset,omitempty"`
}

const (
	PaymentMethodAlipay       = "alipay"
	PaymentMethodStripe       = "stripe"
	PaymentMethodCreem        = "creem"
	PaymentMethodWaffo        = "waffo"
	PaymentMethodWaffoPancake = "waffo_pancake"
	PaymentMethodBalance      = "balance"
)

const (
	PaymentProviderEpay         = "epay"
	PaymentProviderStripe       = "stripe"
	PaymentProviderCreem        = "creem"
	PaymentProviderWaffo        = "waffo"
	PaymentProviderWaffoPancake = "waffo_pancake"
	PaymentProviderBalance      = "balance"
)

var (
	ErrPaymentMethodMismatch = errors.New("payment method mismatch")
	ErrTopUpNotFound         = errors.New("topup not found")
	ErrTopUpStatusInvalid    = errors.New("topup status invalid")
	// The quota errors reach the web console, so they carry message keys.
	ErrInvalidTopUpQuota        error = common.NewMessage("Invalid top-up quota")
	ErrTopUpQuotaLimitExceeded  error = common.NewMessage("Top-up quota limit exceeded")
	ErrWalletQuotaLimitExceeded error = common.NewMessage("Wallet quota limit exceeded")
)

func BuildTopUpRecords(topups []*TopUp) []TopUpRecord {
	records := make([]TopUpRecord, 0, len(topups))
	tradeNos := make([]string, 0, len(topups))
	chainIDs := make([]int, 0)
	for _, topUp := range topups {
		if topUp == nil {
			continue
		}
		records = append(records, TopUpRecord{
			PaymentException: topUp.PaymentReceivedAfterClose > 0,
			Id:               topUp.Id,
			UserId:           topUp.UserId,
			Amount:           normalizeTopUpRecordAmount(topUp),
			BonusUSD:         decimal.New(topUp.BonusCents, -2).InexactFloat64(),
			Money:            topUp.Money,
			TradeNo:          topUp.TradeNo,
			OpenOrderId:      topUp.OpenOrderId,
			PaymentMethod:    topUp.PaymentMethod,
			PaymentProvider:  topUp.PaymentProvider,
			CreateTime:       topUp.CreateTime,
			CompleteTime:     topUp.CompleteTime,
			Status:           topUp.Status,
			OrderType:        "topup",
			// Leave OrderTitle empty so the frontend can localize it as
			// "充值" / "Quota Top-up" based on order_type. Subscription rows
			// override OrderTitle below with the plan title.
			OrderTitle:      "",
			PaymentCurrency: inferPaymentCurrency(topUp.PaymentMethod, topUp.PaymentProvider),
		})
		tradeNos = append(tradeNos, topUp.TradeNo)
		if topUp.PaymentProvider == PaymentProviderChainUSDT {
			chainIDs = append(chainIDs, topUp.Id)
		}
	}

	if len(tradeNos) == 0 {
		return records
	}

	// 批量查用户名
	userIds := make([]int, 0, len(records))
	seenUserIds := map[int]bool{}
	for _, r := range records {
		if r.UserId > 0 && !seenUserIds[r.UserId] {
			seenUserIds[r.UserId] = true
			userIds = append(userIds, r.UserId)
		}
	}
	if len(userIds) > 0 {
		var users []User
		if err := DB.Select("id, username").Where("id IN ?", userIds).Find(&users).Error; err == nil {
			usernameById := make(map[int]string, len(users))
			for _, u := range users {
				usernameById[u.Id] = u.Username
			}
			for i := range records {
				records[i].Username = usernameById[records[i].UserId]
			}
		}
	}

	if len(chainIDs) > 0 {
		var chainOrders []ChainUSDTOrder
		if err := DB.Select("top_up_id", "network", "asset", "quota", "fiat_cents", "bonus_cents", "pay_amount", "pay_cents", "pay_millis", "review_required", "paid_tx", "review_tx").Where("top_up_id IN ?", chainIDs).Find(&chainOrders).Error; err != nil {
			common.SysError("failed to load USDT top-up details: " + err.Error())
		} else {
			byID := make(map[int]ChainUSDTOrder, len(chainOrders))
			for _, order := range chainOrders {
				byID[order.TopUpID] = order
			}
			for i := range records {
				order, ok := byID[records[i].Id]
				if !ok {
					continue
				}
				records[i].ChainNetwork = order.PaymentNetwork()
				records[i].ChainAsset = order.PaymentAsset()
				records[i].PaymentCurrency = order.PaymentAsset()
				if order.FiatCents > 0 {
					records[i].Amount = decimal.New(order.FiatCents+order.BonusCents, -2).InexactFloat64()
				} else if common.QuotaPerUnit > 0 {
					records[i].Amount = decimal.NewFromInt(int64(order.Quota)).Div(decimal.NewFromFloat(common.QuotaPerUnit)).InexactFloat64()
				}
				records[i].Money = order.PaymentAmount().InexactFloat64()
				records[i].ChainAmountCNY = decimal.New(order.FiatCents, -2).InexactFloat64()
				records[i].ChainBonusUSD = decimal.New(order.BonusCents, -2).InexactFloat64()
				records[i].ChainReviewRequired = order.ReviewRequired
				records[i].ChainTxHash = order.PaidTx
				if order.ReviewTx != "" {
					records[i].ChainTxHash = order.ReviewTx
				}
			}
		}
	}

	var orders []SubscriptionOrder
	if err := DB.Select("trade_no", "plan_id", "plan_snapshot", "quantity", "status", "complete_time", "payment_method", "payment_provider").
		Where("trade_no IN ?", tradeNos).Find(&orders).Error; err != nil {
		common.SysError("failed to load subscription orders for topup records: " + err.Error())
		return records
	}
	if len(orders) == 0 {
		return records
	}

	ordersByTradeNo := make(map[string]SubscriptionOrder, len(orders))
	planIds := make([]int, 0, len(orders))
	seenPlanIds := map[int]bool{}
	for _, order := range orders {
		ordersByTradeNo[order.TradeNo] = order
		// Only legacy orders without a purchase snapshot need the catalog.
		if order.PlanSnapshot == "" && order.PlanId > 0 && !seenPlanIds[order.PlanId] {
			seenPlanIds[order.PlanId] = true
			planIds = append(planIds, order.PlanId)
		}
	}

	plansById := map[int]*SubscriptionPlan{}
	if len(planIds) > 0 {
		var plans []*SubscriptionPlan
		if err := DB.Select("id", "title", "total_amount").Where("id IN ?", planIds).Find(&plans).Error; err != nil {
			common.SysError("failed to load subscription plans for topup records: " + err.Error())
		} else {
			for _, plan := range plans {
				plansById[plan.Id] = plan
			}
		}
	}

	for i := range records {
		order, ok := ordersByTradeNo[records[i].TradeNo]
		if !ok {
			continue
		}
		records[i].OrderType = "subscription"
		records[i].Status = order.Status
		records[i].CompleteTime = order.CompleteTime
		records[i].SubscriptionQuantity = max(1, order.Quantity)
		if plan, err := subscriptionPlanFromSnapshot(order.PlanSnapshot, plansById[order.PlanId]); err == nil {
			records[i].OrderTitle = strings.TrimSpace(plan.Title)
			if plan.TotalAmount >= 0 && common.QuotaPerUnit > 0 {
				// Money is already the payment total. Only the quota is per copy.
				unit := decimal.NewFromInt(plan.TotalAmount).Div(decimal.NewFromFloat(common.QuotaPerUnit))
				records[i].SubscriptionUnitAmount = common.GetPointer(unit.InexactFloat64())
				records[i].Amount = unit.Mul(decimal.NewFromInt(int64(records[i].SubscriptionQuantity))).InexactFloat64()
			}
		}
		if records[i].PaymentMethod == "" {
			records[i].PaymentMethod = order.PaymentMethod
		}
		if records[i].PaymentProvider == "" {
			records[i].PaymentProvider = order.PaymentProvider
		}
		records[i].PaymentCurrency = inferPaymentCurrency(records[i].PaymentMethod, records[i].PaymentProvider)
	}

	return records
}

func normalizeTopUpRecordAmount(topUp *TopUp) float64 {
	if topUp == nil {
		return 0
	}
	if topUp.PaymentProvider == PaymentProviderHupijiao || topUp.PaymentProvider == PaymentProviderEpay {
		return topUp.fiatCredit().InexactFloat64()
	}

	switch topUp.PaymentProvider {
	case PaymentProviderChainUSDT:
		return decimal.New(topUp.Amount, -2).InexactFloat64()
	case PaymentProviderCreem:
		if common.QuotaPerUnit <= 0 {
			return 0
		}
		return decimal.NewFromInt(topUp.Amount).Div(decimal.NewFromFloat(common.QuotaPerUnit)).InexactFloat64()
	default:
		return float64(topUp.Amount)
	}
}

func inferPaymentCurrency(paymentMethod string, paymentProvider string) string {
	method := strings.ToLower(strings.TrimSpace(paymentMethod))
	provider := strings.ToLower(strings.TrimSpace(paymentProvider))
	if currency, ok := inferHupijiaoPaymentCurrency(method, provider); ok {
		return currency
	}
	switch {
	case provider == PaymentProviderChainUSDT:
		if method == "" {
			return "USDT"
		}
		return strings.ToUpper(method)
	case provider == PaymentProviderEpay || method == PaymentMethodAlipay || method == "wxpay":
		return "CNY"
	case provider == PaymentProviderStripe || method == PaymentMethodStripe:
		return "USD"
	default:
		return strings.ToUpper(method)
	}
}

func (topUp *TopUp) Insert() error {
	if topUp.CreateTime == 0 {
		topUp.CreateTime = common.GetTimestamp()
	}
	var err error
	err = DB.Create(topUp).Error
	return err
}

func topUpQuotaMaxCurrent(creditedQuota int) (int, error) {
	if creditedQuota <= 0 || creditedQuota > common.MaxWalletQuota {
		return 0, ErrInvalidTopUpQuota
	}
	return common.MaxWalletQuota - creditedQuota, nil
}

// ValidateTopUpQuotaCapacity performs the user-facing pre-payment check. The
// settlement path repeats the same invariant with an atomic conditional
// update, because the wallet balance can change after checkout creation.
func ValidateTopUpQuotaCapacity(userId int, creditedQuota int) error {
	maxCurrentQuota, err := topUpQuotaMaxCurrent(creditedQuota)
	if err != nil {
		return err
	}

	var user User
	if err := DB.Select("quota").Where("id = ?", userId).First(&user).Error; err != nil {
		return err
	}
	if user.Quota > maxCurrentQuota {
		return ErrTopUpQuotaLimitExceeded
	}
	return nil
}

// creditTopUpQuota atomically enforces the wallet ceiling while adding quota.
// Keeping the predicate and increment in one UPDATE prevents two
// concurrent callbacks from both passing a separate read/check.
func creditTopUpQuota(tx *gorm.DB, userId int, creditedQuota int, updates map[string]any) error {
	maxCurrentQuota, err := topUpQuotaMaxCurrent(creditedQuota)
	if err != nil {
		return err
	}

	updateFields := make(map[string]any, len(updates)+1)
	maps.Copy(updateFields, updates)
	updateFields["quota"] = gorm.Expr("quota + ?", creditedQuota)

	result := tx.Model(&User{}).
		Where("id = ? AND quota <= ?", userId, maxCurrentQuota).
		Updates(updateFields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}

	var count int64
	if err := tx.Model(&User{}).Where("id = ?", userId).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return ErrTopUpQuotaLimitExceeded
}

func (topUp *TopUp) Update() error {
	var err error
	err = DB.Save(topUp).Error
	return err
}

// UpdateOpenOrderID preserves settlement fields when a provider response
// arrives after a payment callback has already completed the order.
func (topUp *TopUp) UpdateOpenOrderID() error {
	return DB.Model(&TopUp{}).Where("id = ?", topUp.Id).
		Updates(map[string]any{"open_order_id": topUp.OpenOrderId, "pay_url": topUp.PayUrl, "qrcode_url": topUp.QrcodeUrl}).Error
}

func GetTopUpById(id int) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("id = ?", id).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func GetTopUpByTradeNo(tradeNo string) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("trade_no = ?", tradeNo).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func UpdatePendingTopUpStatus(tradeNo string, expectedPaymentProvider string, targetStatus string) error {
	if tradeNo == "" {
		return errors.New("payment order number not provided")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	return DB.Transaction(func(tx *gorm.DB) error {
		topUp := &TopUp{}
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if expectedPaymentProvider != "" && topUp.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}

		topUp.Status = targetStatus
		return tx.Save(topUp).Error
	})
}

// RechargeEpay 原子完成易支付订单：订单行锁、状态校验、成功更新与用户额度增加
// 在同一个事务内完成，因此同一订单的并发/重复回调（包括多实例部署下）最多充值一次。
// alreadyDone=true 表示订单此前已完成，本次为幂等重复回调。
// 进程内的 LockOrder 只是优化，正确性由本函数的数据库行锁保证。
func RechargeEpay(tradeNo string, actualPaymentMethod string, callerIp string) (alreadyDone bool, err error) {
	if tradeNo == "" {
		return false, errors.New("payment order number not provided")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var quotaToAdd int
	closedPayment := false
	topUp := &TopUp{}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if topUp.PaymentProvider != PaymentProviderEpay {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			alreadyDone = true
			return nil
		}
		closed, closeErr := rejectClosedTopUpPaymentTx(tx, topUp)
		if closeErr != nil {
			return closeErr
		}
		if closed {
			closedPayment = true
			return nil
		}
		if actualPaymentMethod != "" && topUp.PaymentMethod != actualPaymentMethod {
			topUp.PaymentMethod = actualPaymentMethod
		}
		var quotaErr error
		quotaToAdd, quotaErr = topUp.FiatCreditQuota()
		if quotaErr != nil || quotaToAdd <= 0 {
			return ErrInvalidTopUpQuota
		}
		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}
		return creditPaidTopUp(tx, topUp, quotaToAdd, nil)
	})
	if err == nil && closedPayment {
		common.SysError("PAYMENT_REVIEW_REQUIRED: closed Epay order received payment: " + tradeNo)
		return false, ErrSubscriptionPaymentClosed
	}
	if err != nil {
		if !errors.Is(err, ErrTopUpNotFound) && !errors.Is(err, ErrPaymentMethodMismatch) && !errors.Is(err, ErrTopUpStatusInvalid) {
			common.SysError(common.LogText("epay topup failed: %s", err.Error()))
		}
		return false, err
	}
	if alreadyDone {
		return true, nil
	}
	syncCreditUserQuotaCache(topUp.UserId, quotaToAdd, common.LogText("epay topup"))

	common.SysLog(common.LogText("Epay top-up succeeded trade_no=%s user_id=%d quota_to_add=%d money=%.2f", topUp.TradeNo, topUp.UserId, quotaToAdd, topUp.Money))
	RecordTopupLog(topUp.UserId, common.NewMessage("Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"quota": logger.FormatQuota(quotaToAdd), "amount": fmt.Sprintf("%f", topUp.Money)}), callerIp, topUp.PaymentMethod, PaymentProviderEpay)
	UpgradeUserGroupOnTopup(topUp.UserId)
	if err := RefreshUserGroupCache(topUp.UserId); err != nil {
		common.SysError(fmt.Sprintf("failed to refresh user group after epay topup: user_id=%d err=%v", topUp.UserId, err))
	}
	return false, nil
}

func Recharge(referenceId string, customerId string, callerIp string) (err error) {
	if referenceId == "" {
		return errors.New("payment order number not provided")
	}

	var quota int
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where(refCol+" = ?", referenceId).First(topUp).Error
		if err != nil {
			return errors.New("top-up order not found")
		}

		if topUp.PaymentProvider != PaymentProviderStripe {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("invalid top-up order status")
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		err = tx.Save(topUp).Error
		if err != nil {
			return err
		}

		quota, err = common.WalletQuotaFromDecimalStrict(
			decimal.NewFromFloat(topUp.Money).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
		)
		if err != nil || quota <= 0 {
			return ErrInvalidTopUpQuota
		}
		return creditPaidTopUp(tx, topUp, quota, map[string]any{
			"stripe_customer": customerId,
		})
	})

	if err != nil {
		common.SysError(common.LogText("topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	syncCreditUserQuotaCache(topUp.UserId, quota, common.LogText("stripe topup"))

	RecordTopupLog(topUp.UserId, common.NewMessage("Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"quota": logger.FormatQuota(quota), "amount": topUp.Amount}), callerIp, topUp.PaymentMethod, PaymentMethodStripe)

	return nil
}

// topUpQueryWindowSeconds 限制充值记录查询的时间窗口（秒）。
const topUpQueryWindowSeconds int64 = 30 * 24 * 60 * 60

// topUpQueryCutoff 返回允许查询的最早 create_time（秒级 Unix 时间戳）。
func topUpQueryCutoff() int64 {
	return common.GetTimestamp() - topUpQueryWindowSeconds
}

func GetUserTopUps(userId int, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	// Start transaction
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	cutoff := topUpQueryCutoff()

	// Get total count within transaction
	err = tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, cutoff).Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Get paginated topups within same transaction
	err = tx.Where("user_id = ? AND create_time >= ?", userId, cutoff).Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Commit transaction
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// GetAllTopUps 获取全平台的充值记录（管理员使用，不限制时间窗口）
func GetAllTopUps(pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if err = tx.Model(&TopUp{}).Count(&total).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// searchTopUpCountHardLimit 搜索充值记录时 COUNT 的安全上限，
// 防止对超大表执行无界 COUNT 触发 DoS。
const searchTopUpCountHardLimit = 10000

// SearchUserTopUps 按订单号搜索某用户的充值记录
func SearchUserTopUps(userId int, keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, topUpQueryCutoff())
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!' OR open_order_id LIKE ? ESCAPE '!'", pattern, pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to count search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// SearchAllTopUps 按订单号搜索全平台充值记录（管理员使用，不限制时间窗口）
func SearchAllTopUps(keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{})
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!' OR open_order_id LIKE ? ESCAPE '!'", pattern, pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to count search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// ManualCompleteTopUp 管理员手动完成订单并给用户充值
func ManualCompleteTopUp(tradeNo string, callerIp string) error {
	if tradeNo == "" {
		return common.NewMessage("Order number not provided")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var userId int
	var quotaToAdd int
	var payMoney float64
	var paymentMethod string

	err := DB.Transaction(func(tx *gorm.DB) error {
		topUp := &TopUp{}
		// 行级锁，避免并发补单
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return common.NewMessage("Top-up order does not exist")
		}

		// 幂等处理：已成功直接返回
		if topUp.Status == common.TopUpStatusSuccess {
			return nil
		}

		if topUp.Status != common.TopUpStatusPending {
			return common.NewMessage("Order is not pending payment and cannot be completed")
		}

		if topUp.PaymentProvider == PaymentProviderChainUSDT {
			return ErrPaymentMethodMismatch
		}

		// 计算应充值额度：
		// - Stripe 订单：Money 代表经分组倍率换算后的美元数量，直接 * QuotaPerUnit
		// - 虎皮椒订单：Amount 为美元分，/ 100 * QuotaPerUnit
		// - 其他订单（如易支付）：Amount 为美元数量，* QuotaPerUnit
		var quotaErr error
		if topUp.PaymentProvider == PaymentProviderStripe {
			quotaToAdd, quotaErr = common.WalletQuotaFromDecimalStrict(
				decimal.NewFromFloat(topUp.Money).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
			)
		} else if topUp.PaymentProvider == PaymentProviderHupijiao || topUp.PaymentProvider == PaymentProviderEpay {
			quotaToAdd, quotaErr = topUp.FiatCreditQuota()
		} else {
			quotaToAdd, quotaErr = common.WalletQuotaFromDecimalStrict(
				decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
			)
		}
		if quotaErr != nil || quotaToAdd <= 0 {
			return ErrInvalidTopUpQuota
		}

		// 标记完成
		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}

		// 增加用户额度（立即写库，保持一致性）
		if err := creditPaidTopUp(tx, topUp, quotaToAdd, nil); err != nil {
			return err
		}

		userId = topUp.UserId
		payMoney = topUp.Money
		paymentMethod = topUp.PaymentMethod
		return nil
	})

	if err != nil {
		return err
	}

	if quotaToAdd <= 0 {
		return nil
	}
	// 事务外记录日志，避免阻塞
	syncCreditUserQuotaCache(userId, quotaToAdd, common.LogText("manual topup"))
	RecordTopupLog(userId, common.NewMessage("Administrator completed the order, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"quota": logger.FormatQuota(quotaToAdd), "amount": fmt.Sprintf("%f", payMoney)}), callerIp, paymentMethod, "admin")
	return nil
}
func RechargeCreem(referenceId string, customerEmail string, customerName string, callerIp string) (err error) {
	if referenceId == "" {
		return errors.New("payment order number not provided")
	}

	var quota int
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where(refCol+" = ?", referenceId).First(topUp).Error
		if err != nil {
			return errors.New("top-up order not found")
		}

		if topUp.PaymentProvider != PaymentProviderCreem {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("invalid top-up order status")
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		err = tx.Save(topUp).Error
		if err != nil {
			return err
		}

		// Creem 直接使用 Amount 作为充值额度（整数）
		quota, err = common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(topUp.Amount))
		if err != nil || quota <= 0 {
			return ErrInvalidTopUpQuota
		}

		// 构建更新字段，优先使用邮箱，如果邮箱为空则使用用户名
		updateFields := map[string]any{}

		// 如果有客户邮箱，尝试更新用户邮箱（仅当用户邮箱为空时）
		if customerEmail != "" {
			// 先检查用户当前邮箱是否为空
			var user User
			err = tx.Where("id = ?", topUp.UserId).First(&user).Error
			if err != nil {
				return err
			}

			// 如果用户邮箱为空，则更新为支付时使用的邮箱
			if user.Email == "" {
				updateFields["email"] = customerEmail
			}
		}

		return creditPaidTopUp(tx, topUp, quota, updateFields)
	})

	if err != nil {
		common.SysError(common.LogText("creem topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	syncCreditUserQuotaCache(topUp.UserId, quota, common.LogText("creem topup"))

	RecordTopupLog(topUp.UserId, common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"provider": "Creem", "quota": quota, "amount": fmt.Sprintf("%.2f", topUp.Money)}), callerIp, topUp.PaymentMethod, PaymentMethodCreem)

	return nil
}

func RechargeWaffo(tradeNo string, callerIp string) (err error) {
	if tradeNo == "" {
		return errors.New("payment order number not provided")
	}

	var quotaToAdd int
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error
		if err != nil {
			return errors.New("top-up order not found")
		}

		if topUp.PaymentProvider != PaymentProviderWaffo {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status == common.TopUpStatusSuccess {
			return nil // 幂等：已成功直接返回
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("invalid top-up order status")
		}

		quotaToAdd, err = common.WalletQuotaFromDecimalStrict(
			decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
		)
		if err != nil || quotaToAdd <= 0 {
			return ErrInvalidTopUpQuota
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}

		return creditPaidTopUp(tx, topUp, quotaToAdd, nil)
	})

	if err != nil {
		common.SysError(common.LogText("waffo topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	syncCreditUserQuotaCache(topUp.UserId, quotaToAdd, common.LogText("waffo topup"))

	if quotaToAdd > 0 {
		RecordTopupLog(topUp.UserId, common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"provider": "Waffo", "quota": logger.FormatQuota(quotaToAdd), "amount": fmt.Sprintf("%.2f", topUp.Money)}), callerIp, topUp.PaymentMethod, PaymentMethodWaffo)
	}

	return nil
}

func RechargeWaffoPancake(tradeNo string) (err error) {
	if tradeNo == "" {
		return errors.New("payment order number not provided")
	}

	var quotaToAdd int
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error
		if err != nil {
			return errors.New("top-up order not found")
		}

		if topUp.PaymentProvider != PaymentProviderWaffoPancake {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status == common.TopUpStatusSuccess {
			return nil
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("invalid top-up order status")
		}

		quotaToAdd, err = common.WalletQuotaFromDecimalStrict(
			decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
		)
		if err != nil || quotaToAdd <= 0 {
			return ErrInvalidTopUpQuota
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}

		return creditPaidTopUp(tx, topUp, quotaToAdd, nil)
	})

	if err != nil {
		common.SysError(common.LogText("waffo pancake topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	syncCreditUserQuotaCache(topUp.UserId, quotaToAdd, common.LogText("waffo pancake topup"))

	if quotaToAdd > 0 {
		RecordLog(topUp.UserId, LogTypeTopup, common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"provider": "Waffo Pancake", "quota": logger.FormatQuota(quotaToAdd), "amount": fmt.Sprintf("%.2f", topUp.Money)}))
	}

	return nil
}

// UpgradeUserGroupOnTopup upgrades the user to the configured topup upgrade group (default "vip")
// if the user is not already in that group. Called after any successful topup.
func UpgradeUserGroupOnTopup(userId int) {
	upgradeGroup := strings.TrimSpace(setting.TopupUpgradeGroup)
	if upgradeGroup == "" {
		upgradeGroup = "vip"
	}
	groupCol := "`group`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		groupCol = `"group"`
	}
	if err := DB.Model(&User{}).Where("id = ? AND "+groupCol+" <> ?", userId, upgradeGroup).
		Update("group", upgradeGroup).Error; err != nil {
		common.SysError(fmt.Sprintf("failed to upgrade user %d group to %s: %v", userId, upgradeGroup, err))
	}
}
