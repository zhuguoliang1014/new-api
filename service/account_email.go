package service

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"net/url"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

//go:embed templates/account_email.html
var accountEmailHTML string
var accountEmailTemplate = template.Must(template.New("account_email").Parse(accountEmailHTML))

// AccountEmail contains only presentation data. Verification state, lifetime
// enforcement, and delivery continue to belong to the existing auth services.
type AccountEmail struct {
	Kind      string
	Language  string
	Recipient string
	Code      string
	Event     string
	SentAt    time.Time
}

type accountEmailView struct {
	AccountEmail
	SystemName  string
	Subject     string
	Title       string
	Intro       string
	Validity    string
	Timestamp   string
	SecurityURL string
	Text        map[string]string
}

func RenderAccountEmail(email AccountEmail) (string, string, error) {
	switch email.Kind {
	case "bind", "change":
		if _, err := common.ValidateNumericCode(email.Code); err != nil {
			return "", "", errors.New("invalid account email code")
		}
	case "notice", "confirmed":
		if email.Code != "" {
			return "", "", errors.New("security notice must not contain a code")
		}
	default:
		return "", "", errors.New("invalid account email kind")
	}
	if email.SentAt.IsZero() {
		email.SentAt = time.Now()
	}
	args := map[string]any{"SystemName": common.SystemName, "Minutes": int(model.EmailBindingTTL / time.Minute)}
	view := accountEmailView{AccountEmail: email, SystemName: common.SystemName, Text: make(map[string]string)}
	for _, key := range []string{"html_lang", "verification", "account_security", "protect", "updated", "greeting", "instruction", "code_label", "return_to_page", "no_reply", "code_warning", "code_advice", "change_advice", "notice_warning", "notice_advice", "recipient_label", "time_label", "confirmed_badge", "confirmed_advice", "button", "button_fallback", "footer", "support", "account_service"} {
		view.Text[key] = i18n.Translate(email.Language, "account_email."+key, args)
	}
	view.Subject = i18n.Translate(email.Language, "account_email."+email.Kind+"_subject", args)
	view.Title = i18n.Translate(email.Language, "account_email."+email.Kind+"_title", args)
	view.Intro = email.Event
	if email.Kind == "bind" {
		view.Intro = i18n.Translate(email.Language, i18n.MsgEmailBindingNewIntro)
	}
	if email.Kind == "change" {
		view.Intro = i18n.Translate(email.Language, i18n.MsgEmailBindingOldIntro)
	}
	view.Validity = i18n.Translate(email.Language, "account_email.validity", args)
	view.Timestamp = email.SentAt.In(time.FixedZone("UTC+8", 8*60*60)).Format("2006-01-02 15:04") + " (UTC+8)"
	if email.Kind == "notice" || email.Kind == "confirmed" {
		address, err := url.Parse(system_setting.ServerAddress)
		if err == nil && address.Host != "" && address.User == nil && (address.Scheme == "https" || address.Scheme == "http") {
			address.Path, address.RawPath, address.RawQuery, address.Fragment = "/security", "", "", ""
			view.SecurityURL = address.String()
		}
	}
	var body bytes.Buffer
	if err := accountEmailTemplate.Execute(&body, view); err != nil {
		return "", "", err
	}
	return view.Subject, body.String(), nil
}
