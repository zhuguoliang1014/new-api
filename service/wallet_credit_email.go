package service

import (
	"bytes"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var walletCreditEmailOnce sync.Once

type walletCreditEmailView struct {
	walletEmailView
	Snapshot                    model.WalletCreditEmailSnapshot
	Light, GrantedAt, ExpiresAt string
}

func RenderWalletCreditEmail(snapshot model.WalletCreditEmailSnapshot) (string, string, error) {
	if snapshot.Kind != "topup" && snapshot.Kind != "permanent" && snapshot.Kind != "temporary" {
		return "", "", errors.New("invalid wallet credit mail kind")
	}
	account, err := url.Parse(snapshot.SiteURL)
	if err != nil || account.Host == "" || (account.Scheme != "https" && account.Scheme != "http") || account.User != nil {
		return "", "", errors.New("invalid wallet credit mail site URL")
	}
	account.Path, account.RawQuery, account.Fragment = "/dashboard", "", ""
	view := walletCreditEmailView{
		walletEmailView: newWalletEmailView(snapshot.Language, snapshot.SystemName),
		Snapshot:        snapshot,
		Light:           "#edf8f1",
	}
	view.AccountURL = account.String()
	view.BadgeIcon = "✓"
	text := view.Text
	for _, key := range []string{"greeting", "total", "permanent", "temporary", "payment_amount", "reference", "granted_at", "expiry", "validity", "expiry_note", "source", "admin", "type", "permanent_valid", "temporary_valid", "notice_topup", "notice_permanent", "notice_temporary", "snapshot_note", "support"} {
		text[key] = i18n.Translate(snapshot.Language, "wallet_credit_email."+key, map[string]any{"SystemName": snapshot.SystemName})
	}
	for _, key := range []string{"title", "intro", "badge", "amount_label"} {
		text[key] = i18n.Translate(snapshot.Language, "wallet_credit_email."+snapshot.Kind+"_"+key)
	}
	text["button"] = i18n.Translate(snapshot.Language, "wallet_credit_email.button_"+snapshot.Kind)
	view.GrantedAt = emailTime(snapshot.GrantedAt)
	if snapshot.Kind == "permanent" {
		view.Color, view.Dark, view.Light = "#117b76", "#0f625e", "#eef8f6"
	}
	if snapshot.Kind == "temporary" {
		view.Color, view.Dark, view.Light = "#a36717", "#855313", "#fff7e9"
		view.ExpiresAt = emailTime(snapshot.ExpiresAt)
	}
	view.Subject = i18n.Translate(snapshot.Language, "wallet_credit_email.subject", map[string]any{"SystemName": snapshot.SystemName, "Title": text["title"], "Amount": snapshot.Amount})
	var body bytes.Buffer
	if err := walletCreditTemplate.Execute(&body, view); err != nil {
		return "", "", err
	}
	return view.Subject, body.String(), nil
}

func ProcessWalletCreditEmails() error {
	var nextSend time.Time
	for range 20 {
		entries, err := model.ClaimWalletCreditEmails(common.EmailProviderName(), 1)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			break
		}
		entry := entries[0]
		// Leave room for interactive verification mail during a burst of
		// scheduled reminders. Check eligibility after waiting, not before.
		if entry.Provider == "resend" {
			time.Sleep(time.Until(nextSend))
			nextSend = time.Now().Add(time.Second)
		}
		outcome := deliverWalletCreditEmail(entry)
		if err := model.FinishWalletCreditEmail(entry, outcome); err != nil {
			return err
		}
	}
	return nil
}

func deliverWalletCreditEmail(entry model.WalletCreditEmail) string {
	var snapshot model.WalletCreditEmailSnapshot
	if err := common.UnmarshalJsonStr(entry.Snapshot, &snapshot); err != nil {
		return "failed"
	}
	user, err := model.GetUserById(entry.UserID, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "skipped"
	}
	if err != nil {
		return "retry"
	}
	eligible, err := snapshot.PrepareForDelivery(user)
	if err != nil {
		return "retry"
	}
	if !eligible {
		return "skipped"
	}
	subject, body := entry.Subject, entry.HTML
	if subject == "" || body == "" {
		// Older snapshots may carry an empty or English UI language. Keep any
		// already-rendered payload unchanged for idempotent delivery retries.
		snapshot.Language = EmailLanguage
		switch snapshot.Kind {
		case "topup", "permanent", "temporary":
			subject, body, err = RenderWalletCreditEmail(snapshot)
		default:
			subject, body, err = renderCustomerEmail(snapshot)
		}
		if err != nil {
			return "failed"
		}
	}
	saved, err := model.SaveWalletCreditEmailContent(entry, subject, body)
	if err != nil {
		return "retry"
	}
	if !saved {
		return "uncertain"
	}
	err = common.SendEmailWithIdempotency(subject, snapshot.Recipient, body, "wallet-credit/"+entry.EventKey, entry.Provider, snapshot.SystemName)
	if err == nil {
		return "sent"
	}
	outcome := "retry"
	var uncertain *common.EmailDeliveryUncertain
	if errors.As(err, &uncertain) {
		outcome = "uncertain"
	}
	common.SysError("wallet credit email delivery failed: receipt=" + entry.EventKey + " outcome=" + outcome)
	return outcome
}

func StartWalletCreditEmailTask() {
	if !common.IsMasterNode {
		return
	}
	walletCreditEmailOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			var nextCheck time.Time
			for {
				if time.Now().After(nextCheck) {
					if err := model.QueueUpcomingExpiryEmails(); err != nil {
						common.SysError("customer expiry reminder scan failed")
					}
					nextCheck = time.Now().Add(time.Minute)
				}
				if err := ProcessWalletCreditEmails(); err != nil {
					common.SysError("wallet credit email worker failed")
				}
				<-ticker.C
			}
		}()
	})
}
