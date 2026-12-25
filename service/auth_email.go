package service

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
)

//go:embed templates/auth_email.html
var authEmailHTML string

var authEmailTemplate = template.Must(template.New("auth_email").Parse(authEmailHTML))

// AuthEmail contains presentation data for public registration and password recovery.
// Verification state, expiry enforcement, and delivery remain in the existing auth flow.
type AuthEmail struct {
	Kind      string
	Language  string
	Recipient string
	Code      string
	ResetURL  string
}

type authEmailView struct {
	AuthEmail
	HTMLLang       string
	SystemName     string
	Subject        string
	Eyebrow        string
	Title          string
	Greeting       string
	Intro          string
	Instruction    string
	CodeLabel      string
	Validity       string
	WarningTitle   string
	WarningBody    string
	ResetButton    string
	ResetFallback  string
	ResetNotice    string
	Footer         string
	Support        string
	AccountService string
}

func RenderAuthEmail(email AuthEmail) (string, string, error) {
	kind := strings.TrimSpace(email.Kind)
	if kind != "verification" && kind != "reset" {
		return "", "", errors.New("invalid auth email kind")
	}
	if kind == "verification" {
		if len(strings.TrimSpace(email.Code)) != 6 {
			return "", "", errors.New("invalid auth email code")
		}
	} else {
		parsed, err := url.Parse(strings.TrimSpace(email.ResetURL))
		if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return "", "", errors.New("invalid auth email reset URL")
		}
	}

	args := map[string]any{
		"SystemName": common.SystemName,
		"Minutes":    common.VerificationValidMinutes,
	}
	view := authEmailView{
		AuthEmail:      email,
		HTMLLang:       i18n.Translate(email.Language, "auth_email.html_lang", args),
		SystemName:     common.SystemName,
		Greeting:       i18n.Translate(email.Language, "auth_email.greeting", args),
		Footer:         i18n.Translate(email.Language, "auth_email.footer", args),
		Support:        i18n.Translate(email.Language, "auth_email.support", args),
		AccountService: i18n.Translate(email.Language, "auth_email.account_service", args),
		WarningTitle:   i18n.Translate(email.Language, "auth_email.warning_title", args),
		WarningBody:    i18n.Translate(email.Language, "auth_email.warning_body", args),
	}

	if kind == "verification" {
		view.Subject = i18n.Translate(email.Language, "auth_email.verification_subject", args)
		view.Eyebrow = i18n.Translate(email.Language, "auth_email.verification_eyebrow", args)
		view.Title = i18n.Translate(email.Language, "auth_email.verification_title", args)
		view.Intro = i18n.Translate(email.Language, "auth_email.verification_intro", args)
		view.Instruction = i18n.Translate(email.Language, "auth_email.verification_instruction", args)
		view.CodeLabel = i18n.Translate(email.Language, "auth_email.code_label", args)
		view.Validity = i18n.Translate(email.Language, "auth_email.verification_validity", args)
	} else {
		view.Subject = i18n.Translate(email.Language, "auth_email.reset_subject", args)
		view.Eyebrow = i18n.Translate(email.Language, "auth_email.reset_eyebrow", args)
		view.Title = i18n.Translate(email.Language, "auth_email.reset_title", args)
		view.Intro = i18n.Translate(email.Language, "auth_email.reset_intro", args)
		view.ResetButton = i18n.Translate(email.Language, "auth_email.reset_button", args)
		view.ResetFallback = i18n.Translate(email.Language, "auth_email.reset_fallback", args)
		view.ResetNotice = i18n.Translate(email.Language, "auth_email.reset_notice", args)
	}

	var body bytes.Buffer
	if err := authEmailTemplate.Execute(&body, view); err != nil {
		return "", "", err
	}
	return view.Subject, body.String(), nil
}
