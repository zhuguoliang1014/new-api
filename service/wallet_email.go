package service

import (
	"embed"
	"html/template"

	"github.com/QuantumNous/new-api/i18n"
)

//go:embed templates/wallet_email.html templates/wallet_credit_email.html templates/quota_email.html templates/customer_email.html
var walletEmailFiles embed.FS

var (
	customerEmailTemplate = template.Must(template.ParseFS(walletEmailFiles, "templates/wallet_email.html", "templates/customer_email.html"))
	walletCreditTemplate  = template.Must(template.ParseFS(walletEmailFiles, "templates/wallet_email.html", "templates/wallet_credit_email.html"))
	quotaEmailTemplate    = template.Must(template.ParseFS(walletEmailFiles, "templates/wallet_email.html", "templates/quota_email.html"))
)

type walletEmailView struct {
	SystemName, Subject, BadgeIcon, AccountURL string
	Color, Dark                                string
	Text                                       map[string]string
}

func newWalletEmailView(lang, systemName string) walletEmailView {
	text := make(map[string]string)
	for _, key := range []string{"html_lang", "account_notice", "footer", "account_service"} {
		text[key] = i18n.Translate(lang, "wallet_credit_email."+key, map[string]any{"SystemName": systemName})
	}
	return walletEmailView{SystemName: systemName, Color: "#14804a", Dark: "#10663c", Text: text}
}
