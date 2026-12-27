package model

import (
	"crypto/sha256"
	"fmt"
	"math"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const WalletCreditEmailMaxAttempts = 8

// WalletCreditEmail is the shared customer mail outbox. The original table
// and receipt format are retained so in-flight wallet credits survive upgrades.
type WalletCreditEmail struct {
	ID             int64  `gorm:"primaryKey"`
	EventKey       string `gorm:"type:varchar(64);not null;uniqueIndex"`
	UserID         int    `gorm:"not null;index"`
	Snapshot       string `gorm:"type:text;not null"`
	Subject        string `gorm:"type:text;not null"`
	HTML           string `gorm:"type:text;not null"`
	Status         string `gorm:"type:varchar(16);not null;index:idx_wallet_credit_email_due,priority:1"`
	Attempts       int    `gorm:"not null"`
	NextAttemptAt  int64  `gorm:"not null;index:idx_wallet_credit_email_due,priority:2"`
	LeaseUntil     int64  `gorm:"not null"`
	LeaseToken     string `gorm:"type:varchar(64);not null"`
	Provider       string `gorm:"type:varchar(16);not null"`
	FirstAttemptAt int64  `gorm:"not null"`
	CreatedAt      int64  `gorm:"not null"`
	SentAt         int64  `gorm:"not null"`
}

type WalletCreditEmailSnapshot struct {
	Kind          string `json:"kind"`
	Recipient     string `json:"recipient"`
	Language      string `json:"language"`
	SystemName    string `json:"system_name"`
	SiteURL       string `json:"site_url"`
	Amount        string `json:"amount"`
	Total         string `json:"total"`
	Permanent     string `json:"permanent"`
	Temporary     string `json:"temporary"`
	PaymentAmount string `json:"payment_amount,omitempty"`
	Reference     string `json:"reference,omitempty"`
	GrantedAt     int64  `json:"granted_at"`
	ExpiresAt     int64  `json:"expires_at,omitempty"`
	PlanID        int    `json:"plan_id,omitempty"`
	PlanTitle     string `json:"plan_title,omitempty"`
	Quantity      int    `json:"quantity,omitempty"`
	AuthVersion   int64  `json:"auth_version,omitempty"`
}

func walletCreditEmailAmount(quota int) string {
	if common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) || operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		return strconv.Itoa(quota)
	}
	rate := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		rate = 1
	}
	amount := decimal.NewFromInt(int64(quota)).Div(decimal.NewFromFloat(common.QuotaPerUnit)).Mul(decimal.NewFromFloat(rate))
	precision := int32(2)
	if !amount.IsZero() && amount.Abs().LessThan(decimal.NewFromFloat(0.01)) {
		precision = 6
	}
	return operation_setting.GetCurrencySymbol() + amount.StringFixed(precision)
}

func enqueueWalletCreditEmailTx(tx *gorm.DB, user *User, amount int, key string, snapshot WalletCreditEmailSnapshot) error {
	if amount <= 0 {
		return nil
	}
	if strings.TrimSpace(user.Email) == "" {
		return nil
	}
	userID := user.Id
	now := common.GetTimestamp()
	permanent, temporary := user.Quota, 0
	if user.GiftWalletEnabled {
		var gifts []GiftQuota
		if err := tx.Where("user_id = ? AND remaining > 0", userID).Find(&gifts).Error; err != nil {
			return err
		}
		for _, gift := range gifts {
			permanent -= gift.Remaining
			if gift.ExpiresAt > now {
				temporary += gift.Remaining
			}
		}
	}
	snapshot.Language = user.GetSetting().Language
	snapshot.Amount = walletCreditEmailAmount(amount)
	snapshot.Permanent = walletCreditEmailAmount(permanent)
	snapshot.Temporary = walletCreditEmailAmount(temporary)
	snapshot.Total = walletCreditEmailAmount(permanent + temporary)
	return insertEmailTx(tx, user, emailEventKey(key), "pending", snapshot)
}

func emailEventKey(key string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

func insertEmailTx(tx *gorm.DB, user *User, eventKey, status string, snapshot WalletCreditEmailSnapshot) error {
	email := strings.TrimSpace(user.Email)
	recipient, err := mail.ParseAddress(email)
	if err != nil || recipient.Address != email {
		return nil
	}
	snapshot.Recipient = recipient.Address
	common.OptionMapRWMutex.RLock()
	snapshot.SystemName = strings.NewReplacer("\r", " ", "\n", " ").Replace(common.SystemName)
	snapshot.SiteURL = strings.TrimRight(system_setting.ServerAddress, "/")
	common.OptionMapRWMutex.RUnlock()
	now := common.GetTimestamp()
	if snapshot.GrantedAt == 0 {
		snapshot.GrantedAt = now
	}
	payload, err := common.Marshal(snapshot)
	if err != nil {
		return err
	}
	entry := WalletCreditEmail{EventKey: eventKey, UserID: user.Id, Snapshot: string(payload), Status: status, CreatedAt: now, NextAttemptAt: now}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "event_key"}}, DoNothing: true}).Create(&entry).Error
}

// ClaimWalletCreditEmails uses compare-and-swap leases, including on SQLite.
// An interrupted SMTP send is ambiguous and is retained for operator review;
// only the provider with idempotency support can safely reclaim an old lease.
func ClaimWalletCreditEmails(provider string, limit int) ([]WalletCreditEmail, error) {
	now := common.GetTimestamp()
	var candidates []WalletCreditEmail
	// The previous worker only recognizes pending wallet credits. It must not
	// claim newer event types while both releases are live during a rollout.
	ready := []string{"pending", "queued"}
	due := "((status IN ? AND next_attempt_at <= ?) OR (status = ? AND lease_until <= ?))"
	if err := DB.Where(due, ready, now, "sending", now).Order("id").Limit(min(max(limit, 1), 20)).Find(&candidates).Error; err != nil {
		return nil, err
	}
	claimed := make([]WalletCreditEmail, 0, len(candidates))
	for _, entry := range candidates {
		status := "sending"
		if entry.Attempts >= WalletCreditEmailMaxAttempts || (entry.FirstAttemptAt > 0 && entry.FirstAttemptAt < now-int64(23*time.Hour/time.Second)) {
			status = "failed"
		}
		if entry.Status == "sending" && entry.Provider != "resend" {
			status = "uncertain"
		}
		if entry.Provider != "" && entry.Provider != provider {
			status = "uncertain"
		}
		first := entry.FirstAttemptAt
		if first == 0 {
			first = now
		}
		token := common.NewRequestId()
		result := DB.Model(&WalletCreditEmail{}).Where("id = ? AND attempts = ?", entry.ID, entry.Attempts).
			Where(due, ready, now, "sending", now).
			Updates(map[string]any{"status": status, "attempts": entry.Attempts + 1, "first_attempt_at": first, "lease_until": now + 120, "lease_token": token, "provider": provider})
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected == 1 && (status == "uncertain" || status == "failed") {
			common.SysError("wallet credit email requires review: receipt=" + entry.EventKey + " status=" + status)
		}
		if result.RowsAffected == 1 && status == "sending" {
			entry.Status, entry.Provider, entry.LeaseToken = status, provider, token
			entry.Attempts++
			claimed = append(claimed, entry)
		}
	}
	return claimed, nil
}

func FinishWalletCreditEmail(entry WalletCreditEmail, outcome string) error {
	now := common.GetTimestamp()
	status := outcome
	next := now + min(int64(60)<<max(entry.Attempts-1, 0), 3600)
	if outcome == "retry" {
		status = "pending"
		if entry.Attempts >= WalletCreditEmailMaxAttempts {
			status = "failed"
		}
	}
	updates := map[string]any{"status": status, "next_attempt_at": next, "lease_until": 0, "lease_token": ""}
	if outcome == "sent" {
		updates["sent_at"] = now
	}
	return DB.Model(&WalletCreditEmail{}).Where("id = ? AND status = ? AND lease_token = ?", entry.ID, "sending", entry.LeaseToken).Updates(updates).Error
}

func SaveWalletCreditEmailContent(entry WalletCreditEmail, subject, body string) (bool, error) {
	result := DB.Model(&WalletCreditEmail{}).Where("id = ? AND status = ? AND lease_token = ? AND lease_until > ?", entry.ID, "sending", entry.LeaseToken, common.GetTimestamp()).
		Updates(map[string]any{"subject": subject, "html": body, "lease_until": common.GetTimestamp() + 120})
	if result.Error != nil || result.RowsAffected == 1 {
		return result.RowsAffected == 1, result.Error
	}
	// MySQL reports zero changed rows when a retry saves the same immutable
	// content. Check ownership instead of treating that successful no-op as loss.
	var count int64
	err := DB.Model(&WalletCreditEmail{}).Where("id = ? AND status = ? AND lease_token = ? AND lease_until > ?", entry.ID, "sending", entry.LeaseToken, common.GetTimestamp()).Count(&count).Error
	return count == 1, err
}
