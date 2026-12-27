package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// A receipt belongs to one transfer, not the lifetime of the subscription.
// A later quota reset can legitimately produce another remainder.
type SubscriptionRemainderCredit struct {
	Id                 int64 `gorm:"primaryKey"`
	UserId             int   `gorm:"not null;index"`
	UserSubscriptionId int   `gorm:"not null;index"`
	Quota              int   `gorm:"not null"`
	CreatedAt          int64 `gorm:"not null"`
	LogPending         bool  `gorm:"not null;index"`
}

// Exclusive upper bound of 0.10 in the wallet's base currency. The amount
// transferred is always the original integer quota, including fractions of a cent.
func subscriptionRemainderLimit() (int, error) {
	if !positiveFinite(common.QuotaPerUnit) {
		return 0, errors.New("invalid quota unit for subscription remainder")
	}
	return common.WalletQuotaFromDecimalStrict(decimal.NewFromFloat(common.QuotaPerUnit).Shift(-1).Ceil())
}

// The wallet rounds 99.5% usage up to 100%. Compare the remaining 0.5%
// with integer division so even very large totals cannot overflow.
func (s *UserSubscription) roundedFullRemainder(now int64) int64 {
	if s.Status != "active" || s.StartTime > now || s.EndTime <= now || (s.NextResetTime > 0 && s.NextResetTime <= now) {
		return 0
	}
	if s.AmountUsed <= 0 || s.AmountUsed >= s.AmountTotal {
		return 0
	}
	left := s.AmountTotal - s.AmountUsed
	if left > s.AmountTotal/200 {
		return 0
	}
	return left
}

func (c *SubscriptionRemainderCredit) systemLog(username string) *Log {
	other := NewLogOther()
	other.SetPublic("subscription_id", c.UserSubscriptionId)
	other.SetPublic("credited_quota", c.Quota)
	message := common.NewMessage("The remaining {{quota}} from subscription #{{id}} was automatically added to your balance.", map[string]any{
		"quota": logger.FormatQuota(c.Quota), "id": c.UserSubscriptionId,
	})
	return &Log{
		UserId: c.UserId, Username: username, Type: LogTypeSystem, CreatedAt: c.CreatedAt,
		RequestId: fmt.Sprintf("subscription-remainder:%d", c.Id),
		Content:   other.setContent([]*common.Message{message}), Other: other.JSONString(),
	}
}

func (candidate *UserSubscription) creditRemainderIfDue() (int, error) {
	left := candidate.roundedFullRemainder(common.GetTimestamp())
	if left == 0 {
		return 0, nil
	}
	limit, err := subscriptionRemainderLimit()
	if err != nil || left >= int64(limit) {
		return 0, err
	}
	userID := candidate.UserId
	var credit SubscriptionRemainderCredit
	err = DB.Transaction(func(tx *gorm.DB) error {
		// Match the lock order used by subscription freezes. Recheck eligibility
		// after both locks, since a reservation, reset or freeze may have won.
		var user User
		if err := lockForUpdate(tx).Select("id", "username").First(&user, userID).Error; err != nil {
			return err
		}
		var sub UserSubscription
		if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", candidate.Id, userID).First(&sub).Error; err != nil {
			return err
		}
		now := common.GetTimestamp()
		remainder := sub.roundedFullRemainder(now)
		if remainder == 0 || remainder >= int64(limit) {
			return nil
		}
		// Pre-consumption is included in amount_used. New reservations lock the
		// same subscription before inserting their record and cannot race us.
		var pending SubscriptionPreConsumeRecord
		query := tx.Select("id").Where("user_subscription_id = ? AND status = ?", sub.Id, "reserved").Limit(1).Find(&pending)
		if query.Error != nil || query.RowsAffected != 0 {
			return query.Error
		}
		result := tx.Model(&sub).
			Where("amount_used = ? AND amount_total = ?", sub.AmountUsed, sub.AmountTotal).
			Update("amount_used", sub.AmountTotal)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		quota := int(remainder) // bounded by the validated wallet limit
		if err := creditTopUpQuota(tx, userID, quota, nil); err != nil {
			return err
		}
		credit = SubscriptionRemainderCredit{
			UserId: userID, UserSubscriptionId: sub.Id, Quota: quota,
			CreatedAt: now, LogPending: LOG_DB != DB,
		}
		if err := tx.Create(&credit).Error; err != nil {
			return err
		}
		if !credit.LogPending {
			return tx.Create(credit.systemLog(user.Username)).Error
		}
		return nil
	})
	if err != nil || credit.Quota == 0 {
		return 0, err
	}
	syncCreditUserQuotaCache(userID, credit.Quota, "subscription remainder")
	if credit.LogPending {
		err = deliverSubscriptionRemainderLog(credit.Id)
	}
	return credit.Quota, err
}

// A split log database cannot share the balance transaction. Serialize retries
// on the receipt and use its stable ID if only the log write committed.
func deliverSubscriptionRemainderLog(id int64) error {
	if LOG_DB == nil {
		return errors.New("subscription remainder log database unavailable")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		// Claim before writing to a separate database, including on SQLite
		// where SELECT FOR UPDATE is unavailable. Rollback releases the claim.
		claim := tx.Model(&SubscriptionRemainderCredit{}).
			Where("id = ? AND log_pending = ?", id, true).Update("log_pending", false)
		if claim.Error != nil || claim.RowsAffected == 0 {
			return claim.Error
		}
		var credit SubscriptionRemainderCredit
		if err := tx.First(&credit, id).Error; err != nil {
			return err
		}
		var username string
		if err := tx.Model(&User{}).Where("id = ?", credit.UserId).Select("username").Scan(&username).Error; err != nil {
			return err
		}
		logDB := LOG_DB
		if logDB == DB {
			logDB = tx
		}
		log := credit.systemLog(username)
		var count int64
		if err := logDB.Model(&Log{}).Where("request_id = ?", log.RequestId).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		return logDB.Create(log).Error
	})
}

// ProcessSubscriptionRemainders also picks up existing active subscriptions
// and retries transfers that could not be completed at settlement.
func ProcessSubscriptionRemainders(batchSize int) error {
	if batchSize <= 0 {
		return errors.New("subscription remainder batch size must be positive")
	}
	limit, err := subscriptionRemainderLimit()
	if err != nil {
		return err
	}
	var firstErr error
	var pending []int64
	if err := DB.Model(&SubscriptionRemainderCredit{}).Where("log_pending = ?", true).Order("id").Limit(batchSize).Pluck("id", &pending).Error; err != nil {
		return err
	}
	for _, id := range pending {
		if err := deliverSubscriptionRemainderLog(id); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	now := common.GetTimestamp()
	var subs []UserSubscription
	result := DB.Select("id", "user_id", "status", "start_time", "end_time", "next_reset_time", "amount_used", "amount_total").
		Where("status = ? AND start_time <= ? AND end_time > ?", "active", now, now).
		Where("amount_used > 0 AND amount_used < amount_total AND amount_total - amount_used < ?", limit).
		FindInBatches(&subs, batchSize, func(_ *gorm.DB, _ int) error {
			for i := range subs {
				if _, err := subs[i].creditRemainderIfDue(); err != nil && firstErr == nil {
					firstErr = err
				}
			}
			return nil
		})
	return errors.Join(firstErr, result.Error)
}
