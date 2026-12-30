package model

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Official mainland China holiday breaks, including the adjusted days off.
// Ordinary weekends and makeup working days are deliberately not included.
// Update annually after the State Council publishes the next year's schedule.
// 2026: https://www.gov.cn/zhengce/zhengceku/202511/content_7047091.htm
var subscriptionHolidayBreaks = map[int][][2]string{
	2026: {
		{"01-01", "01-03"},
		{"02-15", "02-23"},
		{"04-04", "04-06"},
		{"05-01", "05-05"},
		{"06-19", "06-21"},
		{"09-25", "09-27"},
		{"10-01", "10-07"},
	},
}

var subscriptionHolidayTimezone = time.FixedZone("Asia/Shanghai", 8*60*60)

type SubscriptionFreezePolicy struct {
	Allowed           bool   `json:"allowed"`
	CalendarAvailable bool   `json:"calendar_available"`
	Date              string `json:"date"`
	ServerTime        int64  `json:"server_time"`
}

// GetSubscriptionFreezePolicy never accepts a client date or assumes an unknown
// year's holiday dates. Missing calendars deny new freezes, but never resumes.
func GetSubscriptionFreezePolicy(now int64) SubscriptionFreezePolicy {
	day := time.Unix(now, 0).In(subscriptionHolidayTimezone)
	breaks, known := subscriptionHolidayBreaks[day.Year()]
	policy := SubscriptionFreezePolicy{
		CalendarAvailable: known,
		Date:              day.Format(time.DateOnly),
		ServerTime:        now,
	}
	date := day.Format("01-02")
	for _, holiday := range breaks {
		if date >= holiday[0] && date <= holiday[1] {
			policy.Allowed = true
			break
		}
	}
	return policy
}

// SetUserSubscriptionFrozen uses a desired state instead of toggling, so replayed
// or duplicate requests cannot undo a freeze or extend validity twice.
func SetUserSubscriptionFrozen(userId, subscriptionId int, frozen bool, useFreezeCard ...bool) (*UserSubscription, error) {
	var result *UserSubscription
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = setUserSubscriptionFrozenTx(tx, userId, subscriptionId, frozen, common.GetTimestamp, useFreezeCard...)
		return err
	})
	if err != nil {
		return nil, err
	}
	refreshSubscriptionUserGroupCache(userId, "subscription freeze state change")
	return result, nil
}

func setUserSubscriptionFrozenTx(tx *gorm.DB, userId, subscriptionId int, frozen bool, clock func() int64, useFreezeCard ...bool) (*UserSubscription, error) {
	if userId <= 0 || subscriptionId <= 0 {
		return nil, errors.New("参数错误")
	}
	// Serialize group transitions across this user's subscriptions before
	// locking an individual subscription, including simultaneous freezes.
	var user User
	if err := lockForUpdate(tx).Select("id", "freeze_cards").Where("id = ?", userId).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("订阅不存在")
		}
		return nil, err
	}
	var sub UserSubscription
	if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", subscriptionId, userId).First(&sub).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("订阅不存在")
		}
		return nil, err
	}
	// Check the live server clock after waiting for the row lock. Neither the
	// client date nor a transaction timestamp captured before midnight is used.
	now := clock()
	if frozen && sub.Status == "frozen" {
		return &sub, nil
	}
	if !frozen && sub.Status == "active" && sub.EndTime > now {
		return &sub, nil
	}
	if frozen {
		if sub.Status != "active" || sub.EndTime <= now {
			return nil, errors.New("只能冻结有效订阅")
		}
		plan, err := getUserSubscriptionPlanTx(tx, &sub)
		if err != nil {
			return nil, err
		}
		// Check the locked quota after any due reset and before spending a card.
		if err := maybeResetUserSubscriptionWithPlanTx(tx, &sub, plan, now); err != nil {
			return nil, err
		}
		if !sub.hasRemainingQuota() {
			return nil, common.NewMessage("This subscription has no quota left and cannot be frozen.")
		}
		policy := GetSubscriptionFreezePolicy(now)
		if !policy.Allowed {
			if len(useFreezeCard) == 0 || !useFreezeCard[0] {
				return nil, errors.New("非节假日冻结需确认使用1张冻结卡，请刷新后重试")
			}
			if user.FreezeCards <= 0 {
				return nil, errors.New("冻结卡不足")
			}
			result := tx.Model(&User{}).Where("id = ? AND freeze_cards > 0", userId).
				UpdateColumn("freeze_cards", gorm.Expr("freeze_cards - 1"))
			if result.Error != nil {
				return nil, result.Error
			}
			if result.RowsAffected != 1 {
				return nil, errors.New("冻结卡不足")
			}
			sub.FreezeCardsUsed++
		}
		sub.Status = "frozen"
		sub.FrozenAt = now
		// A second purchase in the same upgraded group may have no previous
		// group snapshot. Recover it from an already frozen sibling so the last
		// active subscription cannot keep upgraded privileges while paused.
		if sub.UpgradeGroup != "" && sub.PrevUserGroup == "" {
			var sibling UserSubscription
			query := tx.Where("user_id = ? AND status = ? AND upgrade_group = ? AND prev_user_group <> ''", userId, "frozen", sub.UpgradeGroup).
				Order("id asc").Limit(1).Find(&sibling)
			if query.Error != nil {
				return nil, query.Error
			}
			if query.RowsAffected > 0 {
				sub.PrevUserGroup = sibling.PrevUserGroup
			}
		}
		if err := tx.Save(&sub).Error; err != nil {
			return nil, err
		}
		if _, err := downgradeUserGroupForSubscriptionTx(tx, &sub, now); err != nil {
			return nil, err
		}
		return &sub, nil
	}
	if sub.Status != "frozen" || sub.FrozenAt <= 0 || now < sub.FrozenAt {
		return nil, errors.New("订阅无法解冻，请刷新后重试")
	}
	pausedSeconds := now - sub.FrozenAt
	// Pause both expiration and periodic quota resets; no quota is granted by
	// freezing. Existing in-flight settlements/refunds still apply to this row.
	for _, timestamp := range []*int64{&sub.EndTime, &sub.LastResetTime, &sub.NextResetTime} {
		if *timestamp <= 0 {
			continue
		}
		if *timestamp > math.MaxInt64-pausedSeconds {
			return nil, errors.New("订阅时间超出有效范围")
		}
		*timestamp += pausedSeconds
	}
	sub.Status = "active"
	sub.FrozenAt = 0
	upgradeGroup := strings.TrimSpace(sub.UpgradeGroup)
	if upgradeGroup != "" {
		var activeCount int64
		if err := tx.Model(&UserSubscription{}).
			Where("user_id = ? AND id <> ? AND status = ? AND end_time > ? AND upgrade_group <> ''", userId, sub.Id, "active", now).
			Count(&activeCount).Error; err != nil {
			return nil, err
		}
		if activeCount == 0 {
			currentGroup, err := getUserGroupByIdTx(tx, userId)
			if err != nil {
				return nil, err
			}
			if currentGroup != upgradeGroup {
				sub.PrevUserGroup = currentGroup
				if err := tx.Model(&User{}).Where("id = ?", userId).Update("group", upgradeGroup).Error; err != nil {
					return nil, err
				}
			}
		}
	}
	if err := tx.Save(&sub).Error; err != nil {
		return nil, err
	}
	return &sub, nil
}

const maxFreezeCardsPerGrant = 1_000_000

// ValidateFreezeCards keeps plan grants within the supported integer range.
func (p *SubscriptionPlan) ValidateFreezeCards() error {
	if p.FreezeCards < 0 || p.FreezeCards > maxFreezeCardsPerGrant {
		return errors.New("赠送冻结卡数量必须为0到1000000之间的整数")
	}
	return nil
}

// GiftUserFreezeCards adds account-wide cards without creating an order or a
// subscription. Check the role and the confirmed balance in the write itself.
func GiftUserFreezeCards(userID, operatorRole, count, expected int) error {
	if userID <= 0 || count < 1 || count > maxFreezeCardsPerGrant || expected < 0 {
		return common.NewMessage("Invalid parameters")
	}
	if expected > math.MaxInt32-count {
		return common.NewMessage("This gift would exceed the freeze card balance limit.")
	}
	query := DB.Model(&User{}).Where("id = ? AND freeze_cards = ?", userID, expected)
	switch operatorRole {
	case common.RoleAdminUser:
		query = query.Where("role < ?", operatorRole)
	case common.RoleRootUser:
		// Root can manage all accounts, including its own.
	default:
		return common.NewMessage("No permission to update users of same or higher permission level")
	}
	result := query.UpdateColumn("freeze_cards", gorm.Expr("freeze_cards + ?", count))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return common.NewMessage("The account or freeze card balance changed. Review the balance before trying again.")
	}
	return nil
}

// A missing offer means the client should finish checkout without a dialog.
type SubscriptionQuickFreeze struct {
	MaxQuantity   int  `json:"max_quantity"`
	UseFreezeCard bool `json:"use_freeze_card"`
}

// SubscriptionIDs only contains usable grants linked to this paid order.
type SubscriptionOrderReceipt struct {
	Paid               bool                     `json:"paid"`
	Quantity           int                      `json:"quantity"`
	PlanTitle          string                   `json:"plan_title"`
	FreezeCardsGranted int                      `json:"freeze_cards_granted"`
	FreezeCards        int                      `json:"freeze_cards"`
	FreezePolicy       SubscriptionFreezePolicy `json:"freeze_policy"`
	SubscriptionIDs    []int                    `json:"subscription_ids"`
	QuickFreeze        *SubscriptionQuickFreeze `json:"quick_freeze,omitempty"`
}

func GetSubscriptionOrderReceipt(order *SubscriptionOrder) (*SubscriptionOrderReceipt, error) {
	if order == nil || order.Id <= 0 || order.Status != common.TopUpStatusSuccess {
		return nil, ErrSubscriptionOrderStatusInvalid
	}
	now := common.GetTimestamp()
	receipt := &SubscriptionOrderReceipt{Paid: true, Quantity: order.Quantity, FreezePolicy: GetSubscriptionFreezePolicy(now), SubscriptionIDs: []int{}}
	if order.PlanSnapshot == "" {
		return receipt, nil
	}
	plan, err := subscriptionPlanFromSnapshot(order.PlanSnapshot, nil)
	if err != nil {
		return nil, err
	}
	receipt.PlanTitle = plan.Title
	if plan.FreezeCards <= 0 {
		return receipt, nil
	}
	var subs []UserSubscription
	if err := DB.Select("id", "status", "end_time", "freeze_cards_granted", "amount_total", "amount_used").
		Where("user_id = ? AND subscription_order_id = ? AND freeze_cards_granted > 0", order.UserId, order.Id).
		Order("id desc").Find(&subs).Error; err != nil {
		return nil, err
	}
	for _, sub := range subs {
		receipt.FreezeCardsGranted += sub.FreezeCardsGranted
		if sub.Status == "active" && sub.EndTime > now && sub.hasRemainingQuota() {
			receipt.SubscriptionIDs = append(receipt.SubscriptionIDs, sub.Id)
		}
	}
	var user User
	if err := DB.Select("freeze_cards").First(&user, order.UserId).Error; err != nil {
		return nil, err
	}
	receipt.FreezeCards = user.FreezeCards
	if order.Quantity < 2 || len(receipt.SubscriptionIDs) == 0 {
		return receipt, nil
	}
	offer := SubscriptionQuickFreeze{MaxQuantity: len(receipt.SubscriptionIDs), UseFreezeCard: !receipt.FreezePolicy.Allowed}
	if offer.UseFreezeCard {
		offer.MaxQuantity = min(offer.MaxQuantity, user.FreezeCards)
		if offer.MaxQuantity <= 0 {
			return receipt, nil
		}
	}

	// Grants are ordered newest first. Use the first ID issued in this batch,
	// including frozen copies, so neither this order nor a later purchase can
	// make a first purchase look like a repeat, even within the same second.
	firstGrantID := subs[len(subs)-1].Id
	prior := DB.Select("id").Where("user_id = ? AND plan_id = ? AND id < ?", order.UserId, order.PlanId, firstGrantID).
		Where("status = ? AND end_time > ?", "active", now).
		Where(subscriptionHasQuotaSQL).
		Limit(1).Find(&UserSubscription{})
	if prior.Error != nil {
		return nil, prior.Error
	}
	if prior.RowsAffected > 0 {
		receipt.QuickFreeze = &offer
	}
	return receipt, nil
}

// Freeze a fixed selection atomically. Replays target the same IDs even if
// another tab has already frozen some of them or paid for the same plan.
func FreezeSubscriptionOrder(userID int, tradeNo string, ids []int, useCards bool) error {
	if userID <= 0 || tradeNo == "" || len(ids) == 0 || len(ids) > MaxSubscriptionOrderQuantity {
		return common.NewMessage("Invalid parameters")
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var order SubscriptionOrder
		if err := tx.Select("id", "quantity").Where("trade_no = ? AND user_id = ? AND status = ?", tradeNo, userID, common.TopUpStatusSuccess).First(&order).Error; err != nil || len(ids) > order.Quantity {
			return ErrSubscriptionOrderNotFound
		}
		var matches int64
		if err := tx.Model(&UserSubscription{}).Where("user_id = ? AND subscription_order_id = ? AND freeze_cards_granted > 0 AND id IN ?", userID, order.Id, ids).Count(&matches).Error; err != nil {
			return err
		}
		if matches != int64(len(ids)) {
			return common.NewMessage("Invalid parameters")
		}
		for _, id := range ids {
			if _, err := setUserSubscriptionFrozenTx(tx, userID, id, true, common.GetTimestamp, useCards); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		refreshSubscriptionUserGroupCache(userID, "subscription order freeze")
	}
	return err
}
