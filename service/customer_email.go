package service

import (
	"bytes"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
)

type customerEmailView struct {
	walletEmailView
	Highlight, Label string
	Details          []emailDetail
}

type emailDetail struct{ Label, Value string }

func emailTime(seconds int64) string {
	return time.Unix(seconds, 0).In(time.FixedZone("UTC+8", 8*60*60)).Format("2006-01-02 15:04") + " (UTC+8)"
}

func renderCustomerEmail(s model.WalletCreditEmailSnapshot) (string, string, error) {
	view := customerEmailView{walletEmailView: newWalletEmailView(s.Language, s.SystemName)}
	translate := func(key string) string { return i18n.Translate(s.Language, "customer_email."+key) }
	detail := func(label, value string) { view.Details = append(view.Details, emailDetail{translate(label), value}) }
	var path, button, badge string
	switch s.Kind {
	case model.EmailSubscriptionPurchased, model.EmailSubscriptionExpiring, model.EmailSubscriptionExpired, model.EmailSubscriptionReset:
		path, button, badge = "/my-wallet?tab=subscription", "subscriptions", "subscription"
		view.Label, view.Highlight = translate("plan"), s.PlanTitle
		if view.Highlight == "" {
			view.Highlight = "#" + strconv.Itoa(s.PlanID)
		}
		switch s.Kind {
		case model.EmailSubscriptionPurchased:
			detail("quantity", strconv.Itoa(s.Quantity))
			detail("starts_at", emailTime(s.GrantedAt))
			detail("expires_at", emailTime(s.ExpiresAt))
		case model.EmailSubscriptionReset:
			detail("reset_at", emailTime(s.GrantedAt))
		default:
			detail("expires_at", emailTime(s.ExpiresAt))
		}
	case model.EmailGiftExpiring:
		path, button, badge = "/dashboard", "balance", "gift"
		view.Label, view.Highlight = translate("remaining_gift"), s.Amount
		detail("expires_at", emailTime(s.ExpiresAt))
	case model.EmailReferralCredited:
		path, button, badge = "/referrals", "rewards", "referral"
		view.Label, view.Highlight = translate("reward"), s.Amount
		detail("credited_at", emailTime(s.GrantedAt))
	case model.EmailAccountDisabled, model.EmailAccountEnabled:
		badge = "account"
		view.Label, view.Highlight = translate("status"), translate(s.Kind+"_state")
		detail("changed_at", emailTime(s.GrantedAt))
		if s.Kind == model.EmailAccountEnabled {
			path, button = "/dashboard", "dashboard"
		}
	default:
		return "", "", errors.New("invalid customer email type")
	}
	view.BadgeIcon = "✓"
	switch s.Kind {
	case model.EmailSubscriptionExpiring, model.EmailGiftExpiring:
		view.Color, view.Dark, view.BadgeIcon = "#996017", "#805019", "!"
	case model.EmailSubscriptionExpired, model.EmailAccountDisabled:
		view.Color, view.Dark, view.BadgeIcon = "#994b38", "#803e30", "!"
	case model.EmailSubscriptionReset, model.EmailReferralCredited:
		view.Color, view.Dark = "#117b76", "#0f625e"
	}
	if base, err := url.Parse(s.SiteURL); path != "" && err == nil && base.Hostname() != "" && base.User == nil && (base.Scheme == "https" || base.Scheme == "http") {
		link, err := base.Parse(path)
		if err != nil {
			return "", "", err
		}
		view.AccountURL = link.String()
		view.Text["button"] = translate("button_" + button)
	}
	view.Text["title"] = translate(s.Kind + "_title")
	view.Text["intro"] = translate(s.Kind + "_intro")
	view.Text["badge"] = translate(badge + "_badge")
	view.Text["support"] = i18n.Translate(s.Language, "account_email.support")
	view.Subject = i18n.Translate(s.Language, "quota_email.subject", map[string]any{"SystemName": s.SystemName, "Title": view.Text["title"]})
	var body bytes.Buffer
	if err := customerEmailTemplate.Execute(&body, view); err != nil {
		return "", "", err
	}
	return view.Subject, body.String(), nil
}
