package model

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	EmailSubscriptionPurchased = "subscription_purchased"
	EmailSubscriptionExpiring  = "subscription_expiring"
	EmailSubscriptionExpired   = "subscription_expired"
	EmailSubscriptionReset     = "subscription_reset"
	EmailGiftExpiring          = "gift_expiring"
	EmailReferralCredited      = "referral_credited"
	EmailAccountDisabled       = "account_disabled"
	EmailAccountEnabled        = "account_enabled"
)

// Use a savepoint for optional mail. A rollback of the business event also
// removes its receipt, while an outbox error must not block payment or access changes.
func queueCustomerEventTx(tx *gorm.DB, userID int, key string, snapshot WalletCreditEmailSnapshot) {
	eventKey := emailEventKey(snapshot.Kind + ":" + key)
	err := tx.Transaction(func(db *gorm.DB) error {
		return enqueueCustomerEmailTx(db, userID, eventKey, snapshot)
	})
	if err != nil {
		common.SysError("customer email enqueue failed: receipt=" + eventKey)
	}
}

func enqueueCustomerEmailTx(tx *gorm.DB, userID int, eventKey string, snapshot WalletCreditEmailSnapshot) error {
	var user User
	result := tx.Select("id", "email", "status").Where("id = ? AND email <> ''", userID).Limit(1).Find(&user)
	if result.Error != nil || result.RowsAffected == 0 || user.Status != snapshot.recipientStatus() {
		return result.Error
	}
	return insertEmailTx(tx, &user, eventKey, "queued", snapshot)
}

func (s WalletCreditEmailSnapshot) recipientStatus() int {
	if s.Kind == EmailAccountDisabled {
		return common.UserStatusDisabled
	}
	return common.UserStatusEnabled
}

func queueAccountStatusEmailTx(tx *gorm.DB, user *User) {
	kind := EmailAccountEnabled
	if user.Status == common.UserStatusDisabled {
		kind = EmailAccountDisabled
	}
	queueCustomerEventTx(tx, user.Id, fmt.Sprintf("%d:%d", user.Id, user.AuthVersion), WalletCreditEmailSnapshot{Kind: kind, AuthVersion: user.AuthVersion})
}

// Multiple copies of the same plan with the same deadline share one notice.
func subscriptionNoticeKey(sub *UserSubscription, deadline int64) string {
	return fmt.Sprintf("%d:%d:%d", sub.UserId, sub.PlanId, deadline)
}

func subscriptionNotice(tx *gorm.DB, kind string, sub *UserSubscription) WalletCreditEmailSnapshot {
	s := WalletCreditEmailSnapshot{Kind: kind, PlanID: sub.PlanId, ExpiresAt: sub.EndTime}
	if plan, err := getUserSubscriptionPlanTx(tx, sub); err == nil && plan != nil {
		s.PlanTitle = plan.Title
	}
	return s
}

const (
	reminderWindow = int64(24 * time.Hour / time.Second)
	// Catch up brief maintenance gaps without mailing historical transitions.
	noticeMaxLag = int64(time.Hour / time.Second)
)

// A short-lived entitlement should not trigger a warning on purchase.
func reminderDue(start, end, now int64) bool {
	return end > now && end-now <= min(reminderWindow, (end-start)/2)
}

// QueueUpcomingExpiryEmails considers only still-usable lots and subscriptions.
// Check receipts before loading users on subsequent sweeps. The unique event key
// also protects against overlapping workers and a restart inside the same window.
func QueueUpcomingExpiryEmails() error {
	now := GetDBTimestamp()
	var subs []UserSubscription
	err := DB.Where("status = ? AND end_time > ? AND end_time <= ?", "active", now, now+reminderWindow).
		FindInBatches(&subs, 200, func(tx *gorm.DB, _ int) error {
			batch := make(map[string]expiryReminder)
			for i := range subs {
				sub := &subs[i]
				if reminderDue(sub.StartTime, sub.EndTime, now) {
					key := emailEventKey(EmailSubscriptionExpiring + ":" + subscriptionNoticeKey(sub, sub.EndTime))
					batch[key] = expiryReminder{userID: sub.UserId, sub: sub}
				}
			}
			return queueExpiryReminders(tx, batch)
		}).Error
	if err != nil {
		return err
	}
	var gifts []GiftQuota
	return DB.Select("id", "user_id", "granted_at", "expires_at").Where("remaining > 0 AND expires_at > ? AND expires_at <= ?", now, now+reminderWindow).
		FindInBatches(&gifts, 200, func(tx *gorm.DB, _ int) error {
			batch := make(map[string]expiryReminder)
			for _, gift := range gifts {
				if reminderDue(gift.GrantedAt, gift.ExpiresAt, now) {
					key := emailEventKey(fmt.Sprintf("%s:%d:%d", EmailGiftExpiring, gift.UserID, gift.ExpiresAt))
					batch[key] = expiryReminder{userID: gift.UserID, giftExpiry: gift.ExpiresAt}
				}
			}
			return queueExpiryReminders(tx, batch)
		}).Error
}

type expiryReminder struct {
	userID     int
	sub        *UserSubscription
	giftExpiry int64
}

func queueExpiryReminders(tx *gorm.DB, batch map[string]expiryReminder) error {
	if len(batch) == 0 {
		return nil
	}
	var existing []string
	if err := tx.Model(&WalletCreditEmail{}).Where("event_key IN ?", slices.Collect(maps.Keys(batch))).Pluck("event_key", &existing).Error; err != nil {
		return err
	}
	for _, key := range existing {
		delete(batch, key)
	}
	for key, reminder := range batch {
		snapshot := WalletCreditEmailSnapshot{Kind: EmailGiftExpiring, ExpiresAt: reminder.giftExpiry}
		if reminder.sub != nil {
			snapshot = subscriptionNotice(tx, EmailSubscriptionExpiring, reminder.sub)
		}
		if err := enqueueCustomerEmailTx(tx, reminder.userID, key, snapshot); err != nil {
			return err
		}
	}
	return nil
}

// PrepareForDelivery rechecks mutable state before every attempt. Only the
// first render uses the current gift balance. Retries reuse the persisted HTML.
func (s *WalletCreditEmailSnapshot) PrepareForDelivery(user *User) (bool, error) {
	if user.Status != s.recipientStatus() || NormalizeEmail(user.Email) != NormalizeEmail(s.Recipient) {
		return false, nil
	}
	now := common.GetTimestamp()
	switch s.Kind {
	case EmailAccountDisabled, EmailAccountEnabled:
		return user.AuthVersion == s.AuthVersion, nil
	case EmailGiftExpiring:
		if s.ExpiresAt <= now {
			return false, nil
		}
		var remaining int
		err := DB.Model(&GiftQuota{}).Select("COALESCE(SUM(remaining), 0)").Where("user_id = ? AND expires_at = ? AND remaining > 0", user.Id, s.ExpiresAt).Scan(&remaining).Error
		s.Amount = walletCreditEmailAmount(remaining)
		return remaining > 0, err
	case EmailSubscriptionExpiring, EmailSubscriptionExpired, EmailSubscriptionReset:
		query := DB.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ?", user.Id, s.PlanID)
		switch s.Kind {
		case EmailSubscriptionExpiring:
			query = query.Where("status = ? AND end_time = ? AND end_time > ?", "active", s.ExpiresAt, now)
		case EmailSubscriptionExpired:
			query = query.Where("status = ? AND end_time = ? AND end_time <= ?", "expired", s.ExpiresAt, now)
		case EmailSubscriptionReset:
			query = query.Where("status = ? AND last_reset_time = ? AND end_time > ? AND (next_reset_time = 0 OR next_reset_time > ?)", "active", s.GrantedAt, now, now)
		}
		var count int64
		err := query.Count(&count).Error
		return count > 0, err
	}
	return true, nil
}
