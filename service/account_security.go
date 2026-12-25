package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

func UnbindAccountOAuth(identity AuthIdentity, providerID int) error {
	enabled := model.AccountLoginMethods{
		Password: common.PasswordLoginEnabled,
		Passkey:  system_setting.PasskeySettingsSnapshot().Enabled,
		WeChat:   common.WeChatAuthEnabled,
	}
	for _, provider := range oauth.GetAllProviders() {
		if !provider.IsEnabled() {
			continue
		}
		if custom, ok := provider.(*oauth.GenericOAuthProvider); ok {
			enabled.CustomProviderIDs = append(enabled.CustomProviderIDs, custom.GetProviderId())
		} else {
			enabled.OAuthColumns = append(enabled.OAuthColumns, provider.ProviderUserIDColumn())
		}
	}
	return model.UnbindUserOAuthForSession(identity, providerID, enabled)
}

// NotifyAccountSecurityChange never includes credentials or tokens. The caller
// records delivery failure independently from the already-committed change.
func NotifyAccountSecurityChange(email, eventKey string, eventArgs ...map[string]any) error {
	if email == "" {
		return nil
	}
	event := i18n.Translate(EmailLanguage, eventKey, eventArgs...)
	kind := "notice"
	if eventKey == i18n.MsgSecurityEventEmailConfirmed {
		kind = "confirmed"
	}
	subject, content, err := RenderAccountEmail(AccountEmail{
		Kind: kind, Language: EmailLanguage, Recipient: email,
		Event: i18n.Translate(EmailLanguage, i18n.MsgEmailSecurityNoticeChanged, map[string]any{"Event": event}),
	})
	if err != nil {
		return err
	}
	return common.SendEmail(subject, email, content)
}
