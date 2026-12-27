package controller

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWalletCreditEmailTest(t *testing.T) *model.User {
	t.Helper()
	user, _ := setupSecurityEnrollmentTest(t)
	previousQPU, previousName, previousURL := common.QuotaPerUnit, common.SystemName, system_setting.ServerAddress
	previousDisplay := *operation_setting.GetGeneralSetting()
	common.QuotaPerUnit, common.SystemName, system_setting.ServerAddress = 500000, "AI Proxy", "https://example.com"
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	t.Cleanup(func() {
		common.QuotaPerUnit, common.SystemName, system_setting.ServerAddress = previousQPU, previousName, previousURL
		*operation_setting.GetGeneralSetting() = previousDisplay
	})
	require.NoError(t, model.DB.Model(user).Updates(map[string]any{"email": "receiver@example.com", "quota": 5000000}).Error)
	require.NoError(t, model.DB.AutoMigrate(&model.TopUp{}, &model.GiftQuota{}, &model.WalletGiftAllocation{}, &model.WalletCreditEmail{}))
	require.NoError(t, model.DB.AutoMigrate(&model.WalletCreditEmail{}))
	require.NoError(t, model.LOG_DB.AutoMigrate(&model.Log{}))
	configureEmailDelivery(t, map[string]string{"EmailProvider": "resend", "ResendApiKey": "test-key", "ResendFrom": "sender@example.com"})
	return user
}

func TestWalletCreditEmailReceiptsAndDuplicateCallbacks(t *testing.T) {
	user := setupWalletCreditEmailTest(t)
	before, err := model.GetUserById(user.Id, false)
	require.NoError(t, err)
	require.Equal(t, 5000000, before.Quota, "outbox migration preserves the existing wallet")
	gift, err := model.GrantGiftQuota(user.Id, 500000, "admin", "existing-gift")
	require.NoError(t, err)
	duplicate, err := model.GrantGiftQuota(user.Id, 500000, "admin", "existing-gift")
	require.NoError(t, err)
	assert.Equal(t, gift.Id, duplicate.Id)
	order := model.TopUp{UserId: user.Id, Amount: 2, Money: 14.6, TradeNo: "receipt-epay-order", PaymentProvider: model.PaymentProviderEpay, PaymentMethod: model.PaymentMethodAlipay, Status: common.TopUpStatusPending, CreateTime: time.Now().Unix()}
	require.NoError(t, model.DB.Create(&order).Error)
	done, err := model.RechargeEpay(order.TradeNo, model.PaymentMethodAlipay, "")
	require.NoError(t, err)
	assert.False(t, done)
	done, err = model.RechargeEpay(order.TradeNo, model.PaymentMethodAlipay, "")
	require.NoError(t, err)
	assert.True(t, done)
	_, err = model.AdjustUserQuota(user.Id, common.RoleRootUser, "add", 1500000, "balance")
	require.NoError(t, err)
	var entries []model.WalletCreditEmail
	require.NoError(t, model.DB.Order("id").Find(&entries).Error)
	require.Len(t, entries, 3)
	var snapshots []model.WalletCreditEmailSnapshot
	for _, entry := range entries {
		var snapshot model.WalletCreditEmailSnapshot
		require.NoError(t, common.UnmarshalJsonStr(entry.Snapshot, &snapshot))
		snapshots = append(snapshots, snapshot)
		assert.Equal(t, "receiver@example.com", snapshot.Recipient)
	}
	assert.Equal(t, "temporary", snapshots[0].Kind)
	assert.Equal(t, gift.ExpiresAt, snapshots[0].ExpiresAt)
	assert.Equal(t, "$13.00", snapshots[1].Total)
	assert.Equal(t, "$12.00", snapshots[1].Permanent)
	assert.Equal(t, "$1.00", snapshots[1].Temporary)
	assert.Equal(t, "CNY 14.60", snapshots[1].PaymentAmount)
	assert.Equal(t, "permanent", snapshots[2].Kind)
	assert.Equal(t, "$16.00", snapshots[2].Total)
	_, err = model.AdjustUserQuota(user.Id, common.RoleRootUser, "subtract", 500000, "balance")
	require.NoError(t, err)
	var count int64
	require.NoError(t, model.DB.Model(&model.WalletCreditEmail{}).Count(&count).Error)
	assert.EqualValues(t, 3, count, "decreases must not send credit-success mail")
}

func TestWalletCreditDeliveryUsesChineseForAllSnapshotLanguages(t *testing.T) {
	user := setupWalletCreditEmailTest(t)
	for _, lang := range []string{"", "en", "zhCN", "zh-TW"} {
		for kind, title := range map[string]string{"topup": "充值成功", "permanent": "永久额度已到账", "temporary": "临时额度已到账"} {
			snapshot, err := common.Marshal(model.WalletCreditEmailSnapshot{
				Language: lang, Kind: kind, SystemName: "AiProxy", Recipient: "receiver@example.com",
				SiteURL: "https://example.com", Amount: "$10.50", Total: "$20.50",
			})
			require.NoError(t, err)
			entry := model.WalletCreditEmail{EventKey: kind + "-" + lang, UserID: user.Id, Snapshot: string(snapshot), Status: "pending"}
			require.NoError(t, model.DB.Create(&entry).Error)
			http.DefaultTransport = emailHTTPTransport(func(request *http.Request) (*http.Response, error) {
				var mail struct{ Subject, HTML string }
				require.NoError(t, common.DecodeJson(request.Body, &mail))
				assert.Equal(t, "[AiProxy] "+title+" · $10.50", mail.Subject)
				assert.Contains(t, mail.HTML, "入账后可用额度")
				assert.Contains(t, mail.HTML, title)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"sent"}`))}, nil
			})
			require.NoError(t, service.ProcessWalletCreditEmails())
			require.NoError(t, model.DB.First(&entry, entry.ID).Error)
			require.Equal(t, "sent", entry.Status)
		}
	}
}

func TestWalletCreditEmailCommitsAndRetriesIndependentlyOfDelivery(t *testing.T) {
	user := setupWalletCreditEmailTest(t)
	_, err := model.AdjustUserQuota(user.Id, common.RoleRootUser, "add", 500000, "balance")
	require.NoError(t, err)
	var firstPayload, firstKey string
	calls := 0
	http.DefaultTransport = emailHTTPTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(request.Body)
		require.NoError(t, err)
		if calls == 1 {
			firstPayload, firstKey = string(body), request.Header.Get("Idempotency-Key")
		} else {
			assert.Equal(t, firstPayload, string(body))
			assert.Equal(t, firstKey, request.Header.Get("Idempotency-Key"))
		}
		status, message := http.StatusServiceUnavailable, `{"message":"temporarily unavailable"}`
		if calls > 1 {
			status, message = 200, `{"id":"delivered"}`
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(message))}, nil
	})
	require.NoError(t, service.ProcessWalletCreditEmails())
	var entry model.WalletCreditEmail
	require.NoError(t, model.DB.First(&entry).Error)
	assert.Equal(t, "pending", entry.Status)
	assert.Equal(t, 1, entry.Attempts)
	require.NoError(t, model.DB.Model(user).Update("quota", 0).Error)
	common.SystemName = "Changed after credit"
	require.NoError(t, service.ProcessWalletCreditEmails())
	assert.Equal(t, 1, calls, "not yet due must not send again")
	require.NoError(t, model.DB.Model(&entry).Update("next_attempt_at", time.Now().Add(-time.Second).Unix()).Error)
	require.NoError(t, service.ProcessWalletCreditEmails())
	require.NoError(t, model.DB.First(&entry, entry.ID).Error)
	assert.Equal(t, "sent", entry.Status)
	assert.Equal(t, 2, calls)
	assert.Contains(t, firstPayload, "AI Proxy")
	assert.Contains(t, firstPayload, "$11.00")
	require.NoError(t, service.ProcessWalletCreditEmails())
	assert.Equal(t, 2, calls)
}

func TestWalletCreditEmailLeasesAndChangedRecipients(t *testing.T) {
	for _, scenario := range []string{"concurrent claim", "SMTP interrupted", "Resend interrupted", "recipient changed", "no email", "rollback"} {
		t.Run(scenario, func(t *testing.T) {
			user := setupWalletCreditEmailTest(t)
			if scenario == "no email" {
				require.NoError(t, model.DB.Model(user).Update("email", "").Error)
			}
			if scenario == "rollback" {
				require.NoError(t, model.DB.Callback().Create().Before("gorm:create").Register("receipt:reject", func(tx *gorm.DB) {
					if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "WalletCreditEmail" {
						tx.AddError(errors.New("outbox unavailable"))
					}
				}))
				t.Cleanup(func() { model.DB.Callback().Create().Remove("receipt:reject") })
			}
			_, err := model.AdjustUserQuota(user.Id, common.RoleRootUser, "add", 500000, "balance")
			if scenario == "rollback" {
				require.Error(t, err)
				stored, err := model.GetUserById(user.Id, false)
				require.NoError(t, err)
				assert.Equal(t, 5000000, stored.Quota)
				return
			}
			require.NoError(t, err)
			if scenario == "no email" {
				var count int64
				require.NoError(t, model.DB.Model(&model.WalletCreditEmail{}).Count(&count).Error)
				assert.Zero(t, count)
				return
			}
			if scenario == "recipient changed" {
				require.NoError(t, model.DB.Model(user).Update("email", "other@example.com").Error)
				http.DefaultTransport = emailHTTPTransport(func(*http.Request) (*http.Response, error) {
					t.Fatal("must not deliver to the previous address")
					return nil, nil
				})
				require.NoError(t, service.ProcessWalletCreditEmails())
				var entry model.WalletCreditEmail
				require.NoError(t, model.DB.First(&entry).Error)
				assert.Equal(t, "skipped", entry.Status)
				return
			}
			provider := "resend"
			if scenario == "SMTP interrupted" {
				provider = "smtp"
			}
			entries, err := model.ClaimWalletCreditEmails(provider, 20)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			another, err := model.ClaimWalletCreditEmails(provider, 20)
			require.NoError(t, err)
			assert.Empty(t, another)
			if scenario == "concurrent claim" {
				require.NoError(t, model.FinishWalletCreditEmail(model.WalletCreditEmail{ID: entries[0].ID, LeaseToken: "wrong-owner"}, "sent"))
				var entry model.WalletCreditEmail
				require.NoError(t, model.DB.First(&entry).Error)
				assert.Equal(t, "sending", entry.Status)
				return
			}
			require.NoError(t, model.DB.Model(&model.WalletCreditEmail{}).Where("id = ?", entries[0].ID).Update("lease_until", time.Now().Add(-time.Second).Unix()).Error)
			another, err = model.ClaimWalletCreditEmails(provider, 20)
			require.NoError(t, err)
			if provider == "smtp" {
				assert.Empty(t, another)
				var entry model.WalletCreditEmail
				require.NoError(t, model.DB.First(&entry).Error)
				assert.Equal(t, "uncertain", entry.Status)
			} else {
				assert.Len(t, another, 1)
			}
		})
	}
}

func TestWalletCreditEmailApprovedTemplates(t *testing.T) {
	setupWalletCreditEmailTest(t)
	output := os.Getenv("WALLET_EMAIL_RENDER_DIR")
	for _, lang := range []string{"zh-CN", "en", "zh-TW"} {
		for _, kind := range []string{"topup", "permanent", "temporary"} {
			snapshot := model.WalletCreditEmailSnapshot{Kind: kind, Language: lang, SystemName: "AI Proxy", Recipient: "reader@example.com", Amount: "$30.00", Permanent: "$39.95", Temporary: "$50.00", Total: "$89.95", SiteURL: "https://example.com", PaymentAmount: "CNY 219.00", Reference: "TEST-ORDER-1", GrantedAt: 1796365800, ExpiresAt: 1798957800}
			subject, body, err := service.RenderWalletCreditEmail(snapshot)
			require.NoError(t, err)
			assert.Contains(t, subject, "$30.00")
			assert.Contains(t, body, "$89.95")
			assert.NotContains(t, body, "ZgotmplZ")
			assert.NotContains(t, body, "wallet_credit_email.")
			if lang == "en" {
				assert.NotRegexp(t, `\p{Han}`, body)
			}
			assert.Contains(t, body, `href="https://example.com/dashboard"`)
			if kind == "temporary" {
				assert.Contains(t, body, "2027-01-03 14:30")
			}
			if lang == "zh-CN" && output != "" {
				require.NoError(t, os.MkdirAll(output, 0700))
				require.NoError(t, os.WriteFile(fmt.Sprintf("%s/%s.html", output, kind), []byte(body), 0600))
			}
		}
	}
	_, body, err := service.RenderWalletCreditEmail(model.WalletCreditEmailSnapshot{Kind: "permanent", Language: "en", SystemName: "<script>alert(1)</script>", Recipient: "<img src=x onerror=alert(1)>", SiteURL: "https://example.com"})
	require.NoError(t, err)
	assert.NotContains(t, body, "<script>")
	assert.NotContains(t, body, "<img src=x")
	_, _, err = service.RenderWalletCreditEmail(model.WalletCreditEmailSnapshot{Kind: "topup", SiteURL: "javascript:alert(1)"})
	require.Error(t, err)
}

func TestWalletCreditEmailSMTPRetainsUncertainDelivery(t *testing.T) {
	for _, acknowledged := range []bool{false, true} {
		t.Run(fmt.Sprintf("DATA acknowledged=%v", acknowledged), func(t *testing.T) {

			user := setupWalletCreditEmailTest(t)
			configureEmailDelivery(t, map[string]string{"EmailProvider": "smtp"})
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			var accepted atomic.Int64
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					conn, err := listener.Accept()
					if err != nil {
						return
					}
					accepted.Add(1)
					_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
					client := textproto.NewConn(conn)
					_ = client.PrintfLine("220 localhost ESMTP")
					for {
						line, err := client.ReadLine()
						if err != nil {
							break
						}
						if line == "DATA" {
							_ = client.PrintfLine("354 Send message")
							_, _ = client.ReadDotBytes()
							if acknowledged {
								_ = client.PrintfLine("250 Accepted")
								_, _ = client.ReadLine() // QUIT acknowledgement is lost.
							}
							break
						}
						_ = client.PrintfLine("250 localhost")
					}
					_ = client.Close()
				}
			}()
			t.Cleanup(func() { _ = listener.Close(); <-done })
			previousPort, previousSSL, previousTLS, previousToken := common.SMTPPort, common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPToken
			common.SMTPPort = listener.Addr().(*net.TCPAddr).Port
			common.SMTPServer, common.SMTPFrom, common.SMTPAccount, common.SMTPToken = "127.0.0.1", "sender@example.com", "", ""
			common.SMTPSSLEnabled, common.SMTPStartTLSEnabled = false, false
			t.Cleanup(func() {
				common.SMTPPort, common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPToken = previousPort, previousSSL, previousTLS, previousToken
			})
			_, err = model.AdjustUserQuota(user.Id, common.RoleRootUser, "add", 500000, "balance")
			require.NoError(t, err)
			require.NoError(t, service.ProcessWalletCreditEmails())
			var entry model.WalletCreditEmail
			require.NoError(t, model.DB.First(&entry).Error)
			expectedStatus := "uncertain"
			if acknowledged {
				expectedStatus = "sent"
			}
			assert.Equal(t, expectedStatus, entry.Status)
			require.NoError(t, service.ProcessWalletCreditEmails())
			assert.EqualValues(t, 1, accepted.Load(), "SMTP acknowledgement loss must not send a receipt twice")
			stored, err := model.GetUserById(user.Id, false)
			require.NoError(t, err)
			assert.Equal(t, 5500000, stored.Quota, "mail acknowledgement failure cannot undo a committed credit")

		})
	}
}

func TestCustomerEmailDeliveryAfterAccountStatusChanges(t *testing.T) {
	user := setupWalletCreditEmailTest(t)
	require.NoError(t, model.DB.First(user, user.Id).Error)
	var subjects []string
	http.DefaultTransport = emailHTTPTransport(func(request *http.Request) (*http.Response, error) {
		var mail struct{ Subject, HTML string }
		require.NoError(t, common.DecodeJson(request.Body, &mail))
		assert.NotEmpty(t, request.Header.Get("Idempotency-Key"))
		assert.Contains(t, mail.HTML, `lang="zh-CN"`)
		assert.NotContains(t, mail.HTML, "receiver@example.com")
		assert.NotContains(t, mail.HTML, "auth_version")
		subjects = append(subjects, mail.Subject)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"sent"}`))}, nil
	})
	setStatus := func(status int) {
		t.Helper()
		user.Status = status
		require.NoError(t, user.Update(false))
	}
	setStatus(common.UserStatusDisabled)
	setStatus(common.UserStatusDisabled)
	require.NoError(t, service.ProcessWalletCreditEmails())
	setStatus(common.UserStatusEnabled)
	setStatus(common.UserStatusDisabled)
	setStatus(common.UserStatusEnabled)
	require.NoError(t, service.ProcessWalletCreditEmails())
	require.NoError(t, service.ProcessWalletCreditEmails())
	assert.Equal(t, []string{"[AI Proxy] 您的账户已停用", "[AI Proxy] 您的账户已恢复使用"}, subjects)
}
