package service

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
)

type quotaEmailView struct {
	walletEmailView
	Remaining string
}

func renderQuotaEmail(lang, titleKey, remaining string) (string, string, error) {
	common.OptionMapRWMutex.RLock()
	systemName := strings.NewReplacer("\r", " ", "\n", " ").Replace(common.SystemName)
	link := PaymentReturnURL("/wallet")
	common.OptionMapRWMutex.RUnlock()

	view := quotaEmailView{walletEmailView: newWalletEmailView(lang, systemName), Remaining: remaining}
	// A missing or invalid site address must not suppress the reminder itself.
	if u, err := url.Parse(link); err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && u.RawQuery == "" && u.Fragment == "" {
		view.AccountURL = u.String()
	}
	kind := "wallet"
	if titleKey == i18n.MsgNotifySubscriptionQuotaLowTitle {
		kind = "subscription"
	}
	text := view.Text
	text["title"] = i18n.Translate(lang, titleKey)
	text["badge"] = i18n.Translate(lang, "quota_email.badge")
	text["snapshot_note"] = i18n.Translate(lang, "quota_email.snapshot_note")
	text["link_fallback"] = i18n.Translate(lang, "quota_email.link_fallback")
	text["support"] = i18n.Translate(lang, "account_email.support")
	for _, key := range []string{"intro", "amount_label", "button"} {
		text[key] = i18n.Translate(lang, "quota_email."+kind+"_"+key)
	}
	view.Subject = i18n.Translate(lang, "quota_email.subject", map[string]any{"SystemName": systemName, "Title": text["title"]})
	var body bytes.Buffer
	if err := quotaEmailTemplate.Execute(&body, view); err != nil {
		return "", "", err
	}
	return view.Subject, body.String(), nil
}
