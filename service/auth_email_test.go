package service

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

func TestRenderAuthVerificationEmail(t *testing.T) {
	previous := common.SystemName
	common.SystemName = "AiProxy"
	t.Cleanup(func() { common.SystemName = previous })

	subject, body, err := RenderAuthEmail(AuthEmail{
		Kind:      "verification",
		Language:  "zh-CN",
		Recipient: "user@example.com",
		Code:      "a1b2c3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if subject != "[AiProxy] 验证邮箱" {
		t.Fatalf("unexpected subject: %s", subject)
	}
	for _, want := range []string{"AiProxy", "user@example.com", "a1b2c3", "验证码有效期", "安全提示"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q", want)
		}
	}
	if strings.Contains(body, "auth_email.") {
		t.Fatal("body contains an untranslated key")
	}
}

func TestRenderAuthPasswordResetEmail(t *testing.T) {
	previous := common.SystemName
	common.SystemName = "AiProxy"
	t.Cleanup(func() { common.SystemName = previous })

	resetURL := "https://example.com/user/reset?email=user%40example.com&token=opaque"
	subject, body, err := RenderAuthEmail(AuthEmail{
		Kind:      "reset",
		Language:  "en",
		Recipient: "user@example.com",
		ResetURL:  resetURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if subject != "[AiProxy] Reset your password" {
		t.Fatalf("unexpected subject: %s", subject)
	}
	for _, want := range []string{"Reset your account password", "Reset password", "https://example.com/user/reset", "only be used once"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q", want)
		}
	}
	if strings.Contains(body, "auth_email.") {
		t.Fatal("body contains an untranslated key")
	}
}

func TestRenderAuthEmailRejectsInvalidInputs(t *testing.T) {
	if _, _, err := RenderAuthEmail(AuthEmail{Kind: "verification", Language: "en", Code: "12"}); err == nil {
		t.Fatal("expected invalid verification code error")
	}
	if _, _, err := RenderAuthEmail(AuthEmail{Kind: "reset", Language: "en", ResetURL: "javascript:alert(1)"}); err == nil {
		t.Fatal("expected invalid reset URL error")
	}
}
