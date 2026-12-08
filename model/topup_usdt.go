package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentProviderChainUSDT = "chain_usdt"
	PaymentMethodUSDT        = "usdt"
	chainUSDTWatchSeconds    = 24 * 3600
	ChainUSDTBEpusdtPending  = "pending"
)

// ChainUSDTOrder holds the exact quote and the durable scanner cursor. The
// legacy per-order addresses remain tracked; new orders share a merchant stream.
type ChainUSDTOrder struct {
	TopUpID          int    `gorm:"primaryKey;autoIncrement:false"`
	MerchantStreamID int64  `gorm:"not null;default:0;index"`
	PlanID           int    `gorm:"not null;default:0;index"`
	BasePayAmount    string `gorm:"size:80;not null;default:''"`
	Network          string `gorm:"size:8;not null;default:'bep20'"`
	Asset            string `gorm:"size:8;not null;default:'USDT'"`
	Address          string `gorm:"size:42;not null;index:idx_chain_usdt_order_address"`
	WalletBranchID   string `gorm:"size:64;not null"`
	BEpusdtTradeID   string `gorm:"column:bepusdt_trade_id;size:64;not null;default:''"`
	PayCents         int64  `gorm:"not null"`
	PayMillis        int64  `gorm:"not null;default:0"`
	PayAmount        string `gorm:"size:80;not null;default:''"`
	Quota            int    `gorm:"type:bigint;not null"`
	NextBlock        int64  `gorm:"not null"`
	NextCheck        int64  `gorm:"not null;index"`
	ReviewRequired   bool   `gorm:"not null;default:false"`
	PaidTx           string `gorm:"size:66;not null;default:''"`
	ReviewTx         string `gorm:"size:66;not null;default:''"`
}

// PaymentAmount preserves quotes created before exact asset amounts were stored.
func (o ChainUSDTOrder) PaymentAmount() decimal.Decimal {
	if o.PayAmount != "" {
		amount, err := decimal.NewFromString(o.PayAmount)
		if err != nil {
			return decimal.Zero
		}
		return amount
	}
	if o.PayMillis > 0 {
		return decimal.New(o.PayMillis, -3)
	}
	return decimal.New(o.PayCents, -2)
}

func (o ChainUSDTOrder) PaymentAsset() string {
	if o.Asset == "" {
		return "USDT"
	}
	return strings.ToUpper(o.Asset)
}

// PaymentNetwork maps orders written before network selection to BEP20.
func (o ChainUSDTOrder) PaymentNetwork() string {
	if o.Network == "" {
		return "bep20"
	}
	return o.Network
}

// ChainUSDTReceipt is the audit record for every observed transfer, including
// uncredited ones. Event identity is scoped to the network.
type ChainUSDTReceipt struct {
	ID               int64
	MerchantStreamID int64  `gorm:"not null;default:0;index"`
	UserID           int    `gorm:"not null;default:0;index"`
	TopUpID          int    `gorm:"not null;index"`
	Network          string `gorm:"size:8;not null;default:'bep20';uniqueIndex:idx_chain_usdt_network_event,priority:1"`
	Asset            string `gorm:"size:8;not null;default:'USDT'"`
	TxHash           string `gorm:"size:66;not null;uniqueIndex:idx_chain_usdt_network_event,priority:2"`
	LogIndex         int64  `gorm:"not null;uniqueIndex:idx_chain_usdt_network_event,priority:3"`
	BlockNumber      int64  `gorm:"not null"`
	Amount           string `gorm:"size:80;not null"`
	Disposition      string `gorm:"size:24;not null"`
}

// MigrateChainUSDTNetwork runs after AutoMigrate has added network, asset, and
// exact-amount columns. Install the new uniqueness guarantee before removing the
// legacy one, so interrupted migrations never allow duplicate chain events.
func MigrateChainUSDTNetwork(db *gorm.DB) error {
	for _, table := range []any{&ChainUSDTOrder{}, &ChainUSDTReceipt{}} {
		if err := db.Model(table).Where("network = ? OR network IS NULL", "").Update("network", "bep20").Error; err != nil {
			return err
		}
		if err := db.Model(table).Where("asset = ? OR asset IS NULL", "").Update("asset", "USDT").Error; err != nil {
			return err
		}
	}
	if !db.Migrator().HasIndex(&ChainUSDTReceipt{}, "idx_chain_usdt_network_event") {
		if err := db.Migrator().CreateIndex(&ChainUSDTReceipt{}, "idx_chain_usdt_network_event"); err != nil {
			return err
		}
	}
	if db.Migrator().HasIndex(&ChainUSDTReceipt{}, "idx_chain_usdt_event") {
		if err := db.Migrator().DropIndex(&ChainUSDTReceipt{}, "idx_chain_usdt_event"); err != nil {
			return err
		}
	}
	// The old address index was unique. New orders deliberately reuse the
	// merchant address; exact payment slots isolate pending orders.
	if db.Migrator().HasIndex(&ChainUSDTOrder{}, "idx_chain_usdt_orders_address") {
		if err := db.Migrator().DropIndex(&ChainUSDTOrder{}, "idx_chain_usdt_orders_address"); err != nil {
			return err
		}
	}
	return nil
}

func chainUSDTNetwork(network string) (string, error) {
	if network == "" {
		return "bep20", nil
	}
	switch network {
	case "bep20", "erc20", "trc20", "polygon":
		return network, nil
	default:
		return "", ErrPaymentMethodMismatch
	}
}

func chainPaymentAsset(network, asset string) (string, error) {
	asset = strings.ToUpper(asset)
	if asset == "" {
		asset = "USDT"
	}
	switch {
	case asset == "USDT":
		return asset, nil
	case asset == "USDC" && network != "trc20":
		return asset, nil
	default:
		return "", ErrPaymentMethodMismatch
	}
}

func LatestChainUSDTOrder(ctx context.Context, userID int) (*TopUp, *ChainUSDTOrder, error) {
	return LatestChainUSDTOrderForNetwork(ctx, userID, "bep20")
}

func LatestChainUSDTOrderForNetwork(ctx context.Context, userID int, network string) (*TopUp, *ChainUSDTOrder, error) {
	return LatestChainAssetOrder(ctx, userID, network, "USDT")
}

func LatestChainAssetOrder(ctx context.Context, userID int, network, asset string) (*TopUp, *ChainUSDTOrder, error) {
	network, err := chainUSDTNetwork(network)
	if err != nil {
		return nil, nil, err
	}
	asset, err = chainPaymentAsset(network, asset)
	if err != nil {
		return nil, nil, err
	}
	return latestChainAssetOrder(DB.WithContext(ctx), userID, network, asset)
}

func latestChainAssetOrder(db *gorm.DB, userID int, network, asset string) (*TopUp, *ChainUSDTOrder, error) {
	query := db.Model(&TopUp{}).Select("top_ups.*").
		Joins("JOIN chain_usdt_orders ON chain_usdt_orders.top_up_id = top_ups.id").
		Where("top_ups.user_id = ? AND top_ups.payment_provider = ?", userID, PaymentProviderChainUSDT)
	if network == "bep20" {
		query = query.Where("chain_usdt_orders.network IN ?", []string{"bep20", ""})
	} else {
		query = query.Where("chain_usdt_orders.network = ?", network)
	}
	if asset == "USDT" {
		query = query.Where("chain_usdt_orders.asset IN ?", []string{"USDT", ""})
	} else {
		query = query.Where("chain_usdt_orders.asset = ?", asset)
	}
	var topUp TopUp
	if err := query.Order("top_ups.id DESC").Take(&topUp).Error; err != nil {
		return nil, nil, err
	}
	var order ChainUSDTOrder
	if err := db.Take(&order, topUp.Id).Error; err != nil {
		return nil, nil, err
	}
	order.Network = network
	order.Asset = asset
	return &topUp, &order, nil
}

func CreateChainUSDTOrder(ctx context.Context, userID int, payCents, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool) (*TopUp, *ChainUSDTOrder, error) {
	if payCents < 1 || payCents > 100000 {
		return nil, nil, ErrInvalidTopUpQuota
	}
	return CreateChainUSDTOrderForNetwork(ctx, userID, payCents*10, creditCents, quota, firstBlock, xpub, useBEpusdt, "bep20")
}

func CreateChainUSDTOrderForNetwork(ctx context.Context, userID int, payMillis, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool, network string) (*TopUp, *ChainUSDTOrder, error) {
	return CreateChainAssetOrder(ctx, userID, decimal.New(payMillis, -3), creditCents, quota, firstBlock, xpub, useBEpusdt, network, "USDT")
}

func CreateChainAssetOrder(ctx context.Context, userID int, payAmount decimal.Decimal, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool, network, asset string) (*TopUp, *ChainUSDTOrder, error) {
	network, err := chainUSDTNetwork(network)
	if err != nil {
		return nil, nil, err
	}
	asset, err = chainPaymentAsset(network, asset)
	if err != nil {
		return nil, nil, err
	}
	if payAmount.LessThan(decimal.New(1, -3)) || payAmount.GreaterThan(decimal.NewFromInt(1000)) || !payAmount.Equal(payAmount.Truncate(3)) || creditCents < 0 {
		return nil, nil, ErrInvalidTopUpQuota
	}
	now := common.GetTimestamp()
	topUp := &TopUp{
		UserId: userID, Amount: creditCents, Money: payAmount.InexactFloat64(),
		TradeNo: asset + common.GetUUID(), PaymentMethod: strings.ToLower(asset), PaymentProvider: PaymentProviderChainUSDT,
		CreateTime: now, Status: common.TopUpStatusPending,
	}
	order := &ChainUSDTOrder{Network: network, Asset: asset, PayAmount: payAmount.String(), PayCents: payAmount.Shift(2).IntPart(), PayMillis: payAmount.Shift(3).IntPart(), Quota: quota, NextBlock: firstBlock, NextCheck: now, WalletBranchID: fmt.Sprintf("%x", sha256.Sum256([]byte(xpub)))}
	if useBEpusdt {
		order.BEpusdtTradeID = ChainUSDTBEpusdtPending
	}
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "status").Take(&user, userID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrTopUpStatusInvalid
		}
		previous, previousOrder, err := latestChainAssetOrder(tx, userID, network, asset)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if previous != nil && previous.Status == common.TopUpStatusPending && previous.CreateTime+SubscriptionPendingOrderTTLSeconds > now {
			topUp, order = previous, previousOrder
			return nil
		}
		maxQuota, err := topUpQuotaMaxCurrent(quota)
		if err != nil {
			return err
		}
		if user.Quota > maxQuota {
			return ErrWalletQuotaLimitExceeded
		}
		if err := tx.Create(topUp).Error; err != nil {
			return err
		}
		if topUp.Id <= 0 || topUp.Id >= 1<<31 {
			return errors.New("USDT address index exhausted")
		}
		address, err := chainpay.DepositAddressForNetwork(xpub, uint32(topUp.Id), network)
		if err != nil {
			return err
		}
		order.TopUpID, order.Address = topUp.Id, address

		return tx.Create(order).Error
	})
	return topUp, order, err
}

// RegisterChainUSDTBEpusdtOrder persists the gateway binding before publishing a QR code.
func RegisterChainUSDTBEpusdtOrder(ctx context.Context, topUpID int, tradeID string) error {
	db := DB.WithContext(ctx)
	updated := db.Model(&ChainUSDTOrder{}).Where("top_up_id = ? AND bepusdt_trade_id = ?", topUpID, ChainUSDTBEpusdtPending).
		Update("bepusdt_trade_id", tradeID)
	if updated.Error != nil || updated.RowsAffected == 1 {
		return updated.Error
	}
	// Another request can complete the same idempotent registration first.
	return db.Where("top_up_id = ? AND bepusdt_trade_id = ?", topUpID, tradeID).Take(&ChainUSDTOrder{}).Error
}

// QueueChainUSDTBEpusdtScan only moves the next scan forward. A notification
// cannot credit quota, advance the block cursor, or restart a retired scan.
func QueueChainUSDTBEpusdtScan(ctx context.Context, event chainpay.BEpusdtNotification) error {
	db := DB.WithContext(ctx)
	var topUp TopUp
	if err := db.Select("id", "trade_no").Where("trade_no = ? AND payment_provider = ?", event.OrderID, PaymentProviderChainUSDT).Take(&topUp).Error; err != nil {
		return err
	}
	if topUp.TradeNo != event.OrderID {
		return gorm.ErrRecordNotFound
	}
	var order ChainUSDTOrder
	if err := db.Where("top_up_id = ? AND bepusdt_trade_id = ?", topUp.Id, event.TradeID).Take(&order).Error; err != nil {
		return err
	}
	orderNetwork, err := chainUSDTNetwork(order.Network)
	if err != nil || event.TradeID != order.BEpusdtTradeID || order.BEpusdtTradeID == "" || order.BEpusdtTradeID == ChainUSDTBEpusdtPending {
		return gorm.ErrRecordNotFound
	}
	asset, err := chainPaymentAsset(orderNetwork, order.PaymentAsset())
	if err != nil {
		return gorm.ErrRecordNotFound
	}
	// The pinned gateway omits trade_type. Bind notifications to the stored
	// order's network and asset; a supplied type can only confirm that binding.
	tradeType := strings.ToLower(asset) + "." + orderNetwork
	if event.TradeType != "" && event.TradeType != tradeType {
		return gorm.ErrRecordNotFound
	}
	addressMatches := event.Address == order.Address
	if orderNetwork != "trc20" {
		addressMatches = strings.EqualFold(event.Address, order.Address)
	}
	if !addressMatches {
		return gorm.ErrRecordNotFound
	}
	now := common.GetTimestamp()
	return func() error {
		if order.MerchantStreamID > 0 {
			return db.Model(&ChainMerchantStream{}).Where("id = ? AND next_check > ?", order.MerchantStreamID, now).Update("next_check", now).Error
		}
		return db.Model(&ChainUSDTOrder{}).Where("top_up_id = ? AND next_check > ?", topUp.Id, now).Update("next_check", now).Error
	}()
}

func DueChainUSDTOrders(ctx context.Context, now int64, limit int) ([]ChainUSDTOrder, error) {
	var orders []ChainUSDTOrder
	err := DB.WithContext(ctx).Where("merchant_stream_id = 0 AND next_check > 0 AND next_check <= ?", now).
		Order("next_check ASC, top_up_id ASC").Limit(limit).Find(&orders).Error
	return orders, err
}

func DeferChainUSDTCheck(ctx context.Context, order ChainUSDTOrder, nextCheck int64) error {
	return DB.WithContext(ctx).Model(&ChainUSDTOrder{}).
		Where("top_up_id = ? AND next_block = ? AND next_check = ?", order.TopUpID, order.NextBlock, order.NextCheck).
		Update("next_check", nextCheck).Error
}

type chainUSDTScanEffect struct {
	topUp                                TopUp
	credited                             int
	creditedAsset, creditedAmount        string
	subscriptionTitle, subscriptionGroup string
	reviews                              []ChainUSDTReceipt
}

// ApplyChainUSDTScan retains settlement for legacy per-order addresses.
func ApplyChainUSDTScan(ctx context.Context, scanned ChainUSDTOrder, through, head int64, transfers []chainpay.Transfer) error {
	now := common.GetTimestamp()
	var effect chainUSDTScanEffect
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		effect, err = applyChainUSDTScanTx(tx, scanned, through, head, transfers, now)
		return err
	})
	if err != nil {
		return err
	}
	finishChainUSDTScan(effect)
	return nil
}

func applyChainUSDTScanTx(tx *gorm.DB, scanned ChainUSDTOrder, through, head int64, transfers []chainpay.Transfer, now int64) (chainUSDTScanEffect, error) {
	var effect chainUSDTScanEffect

	var order ChainUSDTOrder
	if err := lockForUpdate(tx).Take(&order, scanned.TopUpID).Error; err != nil {
		return effect, err
	}
	network, err := chainUSDTNetwork(order.Network)
	if err != nil {
		return effect, err
	}
	asset, err := chainPaymentAsset(network, order.PaymentAsset())
	if err != nil {
		return effect, err
	}
	scannedNetwork, err := chainUSDTNetwork(scanned.Network)
	if err != nil || scannedNetwork != network || scanned.PaymentAsset() != asset || scanned.Address != order.Address || scanned.WalletBranchID != order.WalletBranchID {
		return effect, ErrPaymentMethodMismatch
	}
	order.Network = network
	order.Asset = asset
	if order.NextBlock != scanned.NextBlock || order.NextCheck != scanned.NextCheck || (order.MerchantStreamID == 0 && order.NextCheck == 0) {
		return effect, nil
	}
	if err := lockForUpdate(tx).Take(&effect.topUp, scanned.TopUpID).Error; err != nil {
		return effect, err
	}
	if effect.topUp.PaymentProvider != PaymentProviderChainUSDT || strings.ToUpper(effect.topUp.PaymentMethod) != asset {
		return effect, ErrPaymentMethodMismatch
	}
	quoted := order.PaymentAmount()
	if !quoted.IsPositive() {
		return effect, ErrInvalidTopUpQuota
	}
	expiryObserved := false
	for _, transfer := range transfers {
		receipt := ChainUSDTReceipt{TopUpID: effect.topUp.Id, UserID: effect.topUp.UserId, Network: network, Asset: asset, TxHash: transfer.Hash, LogIndex: transfer.Index, BlockNumber: transfer.Block, Amount: transfer.Amount.String(), Disposition: "amount_mismatch"}
		if effect.topUp.Status == common.TopUpStatusSuccess {
			receipt.Disposition = "extra_payment"
		} else {
			closed := false
			if effect.topUp.Status == common.TopUpStatusPending && transfer.Timestamp > 0 {
				// Finality may arrive after the checkout deadline. A still-pending
				// order is judged by its validated block time, never by scan time.
				closed = transfer.Timestamp < effect.topUp.CreateTime || transfer.Timestamp >= effect.topUp.CreateTime+SubscriptionPendingOrderTTLSeconds
				if transfer.Timestamp >= effect.topUp.CreateTime+SubscriptionPendingOrderTTLSeconds {
					expiryObserved = true
					if effect.topUp.PaymentReceivedAfterClose == 0 {
						effect.topUp.PaymentReceivedAfterClose = now
						if err := tx.Model(&effect.topUp).Update("payment_received_after_close", now).Error; err != nil {
							return effect, err
						}
					}
				}
			} else {
				var err error
				closed, err = rejectClosedTopUpPaymentTx(tx, &effect.topUp)
				if err != nil {
					return effect, err
				}
			}
			if closed {
				receipt.Disposition = "closed_order"
				if effect.topUp.Status == common.TopUpStatusPending && transfer.Timestamp == 0 {
					effect.topUp.Status = common.TopUpStatusExpired
				}
			} else if transfer.Amount.Equal(quoted) {
				receipt.Disposition = "credited"
			}
		}
		if order.MerchantStreamID > 0 {
			var stream ChainMerchantStream
			if err := tx.Take(&stream, order.MerchantStreamID).Error; err != nil {
				return effect, err
			}
			receipt.MerchantStreamID = stream.ID
		}
		if err := tx.Create(&receipt).Error; err != nil {
			return effect, err
		}
		if receipt.Disposition == "credited" {
			effect.topUp.CompleteTime = now
			var err error
			if order.PlanID > 0 {
				effect.subscriptionTitle, effect.subscriptionGroup, err = completeChainSubscriptionTx(tx, &effect.topUp, order)
			} else {
				err = creditPaidTopUp(tx, &effect.topUp, order.Quota, nil)
			}
			if errors.Is(err, ErrTopUpQuotaLimitExceeded) || errors.Is(err, gorm.ErrRecordNotFound) {
				receipt.Disposition = "wallet_unavailable"
				if err := tx.Model(&receipt).Update("disposition", receipt.Disposition).Error; err != nil {
					return effect, err
				}
			} else if err != nil {
				return effect, err
			} else {
				effect.topUp.Status = common.TopUpStatusSuccess
				if err := tx.Model(&effect.topUp).Updates(map[string]any{"status": effect.topUp.Status, "complete_time": now}).Error; err != nil {
					return effect, err
				}
				if order.PlanID == 0 {
					effect.credited = order.Quota
				}
				effect.creditedAsset = asset
				effect.creditedAmount = quoted.StringFixed(3)
				order.PaidTx = transfer.Hash
			}
		}
		if receipt.Disposition != "credited" {
			order.ReviewRequired = true
			order.ReviewTx = transfer.Hash
			effect.reviews = append(effect.reviews, receipt)
		}
	}
	if effect.topUp.Status == common.TopUpStatusPending && (expiryObserved || now >= effect.topUp.CreateTime+chainUSDTWatchSeconds && through >= head) {
		effect.topUp.Status = common.TopUpStatusExpired
		if err := tx.Model(&effect.topUp).Updates(map[string]any{"status": effect.topUp.Status, "complete_time": now}).Error; err != nil {
			return effect, err
		}
	}
	if through >= order.NextBlock {
		order.NextBlock = through + 1
	}
	switch {
	case now >= effect.topUp.CreateTime+chainUSDTWatchSeconds && through >= head:
		order.NextCheck = 0
	case through < head:
		order.NextCheck = now
	case effect.topUp.Status != common.TopUpStatusPending || now >= effect.topUp.CreateTime+SubscriptionPendingOrderTTLSeconds:
		order.NextCheck = now + 180
	default:
		order.NextCheck = now + 15
	}
	return effect, tx.Save(&order).Error
}

func finishChainUSDTScan(effect chainUSDTScanEffect) {
	if effect.subscriptionTitle != "" {
		if effect.subscriptionGroup != "" {
			refreshSubscriptionUserGroupCache(effect.topUp.UserId, "chain subscription payment")
		}
		RecordLog(effect.topUp.UserId, LogTypeTopup, common.NewMessage("Subscription purchased, plan: {{plan}}, payment amount: {{amount}}, payment method: {{method}}", map[string]any{"plan": effect.subscriptionTitle, "amount": effect.creditedAmount + " " + effect.creditedAsset, "method": effect.topUp.PaymentMethod}))
	}
	if effect.credited > 0 {
		syncCreditUserQuotaCache(effect.topUp.UserId, effect.credited, "chain topup")
		RecordTopupLog(effect.topUp.UserId, common.NewMessage("Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{
			"quota": logger.FormatQuota(effect.credited), "amount": effect.creditedAmount + " " + effect.creditedAsset,
		}), "", effect.topUp.PaymentMethod, effect.topUp.PaymentProvider)
		UpgradeUserGroupOnTopup(effect.topUp.UserId)
	}
	for _, review := range effect.reviews {
		common.SysError(fmt.Sprintf("PAYMENT_REVIEW_REQUIRED: user=%d address_id=%d network=%s asset=%s order=%s tx=%s log=%d disposition=%s", review.UserID, review.MerchantStreamID, review.Network, review.Asset, effect.topUp.TradeNo, review.TxHash, review.LogIndex, review.Disposition))
	}
}
