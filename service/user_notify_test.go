package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A low-balance reminder goes out once, on the charge that takes a wallet or
// subscription balance below the threshold. A balance already below it earns
// nothing more until a top-up lifts it back above the line. The site switch
// and the user's switch both turn reminders off; a user who never chose gets
// them.
func TestQuotaReminderFiresOncePerDrop(t *testing.T) {
	previousEnabled, previousThreshold := common.QuotaRemindEnabled, common.QuotaRemindThreshold
	t.Cleanup(func() {
		common.QuotaRemindEnabled, common.QuotaRemindThreshold = previousEnabled, previousThreshold
	})
	common.QuotaRemindThreshold = 1000
	on, off := true, false
	// changes move the balance from start: negative ones are charges, which
	// may remind; positive ones are top-ups. want holds one entry per charge.
	for _, tc := range []struct {
		name        string
		siteEnabled bool
		setting     dto.UserSetting
		start       int64
		changes     []int64
		want        []bool
	}{
		{
			name:        "never chosen: one reminder per drop, again after a top-up",
			siteEnabled: true,
			start:       1500,
			changes:     []int64{-400, -200, -300, +1500, -1200},
			want:        []bool{false, true, false, true},
		},
		{
			name:        "switched on with its own threshold",
			siteEnabled: true,
			setting:     dto.UserSetting{QuotaWarningEnabled: &on, QuotaWarningThreshold: 5000},
			start:       6000,
			changes:     []int64{-500, -600, -2000},
			want:        []bool{false, true, false},
		},
		{
			name:        "a charge that lands exactly on the threshold does not remind",
			siteEnabled: true,
			start:       1200,
			changes:     []int64{-200, -1},
			want:        []bool{false, true},
		},
		{
			name:        "user switched off",
			siteEnabled: true,
			setting:     dto.UserSetting{QuotaWarningEnabled: &off},
			start:       1500,
			changes:     []int64{-600},
			want:        []bool{false},
		},
		{
			name:    "site switched off",
			setting: dto.UserSetting{QuotaWarningEnabled: &on},
			start:   1500,
			changes: []int64{-600},
			want:    []bool{false},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			common.QuotaRemindEnabled = tc.siteEnabled
			got := make([]bool, 0, len(tc.want))
			balance := tc.start
			for _, change := range tc.changes {
				if change < 0 {
					got = append(got, quotaReminderDue(tc.setting, balance, balance+change))
				}
				balance += change
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

// Channel notices go to every enabled administrator whose channel switch is
// on, in that administrator's saved language. Until an administrator chooses,
// root receives them and other administrators do not; other users never do.
func TestChannelNoticesFollowEachAdministratorsSwitch(t *testing.T) {
	previousDB := model.DB
	previousCache, previousRedis := common.MemoryCacheEnabled, common.RedisEnabled
	previousNotifyLimit := constant.NotifyLimitCount
	previousClient, previousWorker := httpClient, system_setting.WorkerUrl
	fetch := system_setting.GetFetchSetting()
	previousFetch := *fetch
	t.Cleanup(func() {
		model.DB = previousDB
		common.MemoryCacheEnabled, common.RedisEnabled = previousCache, previousRedis
		constant.NotifyLimitCount = previousNotifyLimit
		httpClient, system_setting.WorkerUrl = previousClient, previousWorker
		*fetch = previousFetch
	})
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.User{}))
	model.DB = database
	common.MemoryCacheEnabled, common.RedisEnabled = false, false
	constant.NotifyLimitCount = 100

	var mutex sync.Mutex
	received := map[string][]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload WebhookPayload
		if err := common.DecodeJson(r.Body, &payload); err == nil {
			mutex.Lock()
			recipient := strings.TrimPrefix(r.URL.Path, "/")
			received[recipient] = append(received[recipient], payload.Type+" "+payload.Title)
			mutex.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	httpClient, system_setting.WorkerUrl = server.Client(), ""
	fetch.EnableSSRFProtection = false

	on, off := true, false
	for _, user := range []struct {
		name     string
		role     int
		status   int
		receives *bool
		language string
	}{
		{"root-never-chose", common.RoleRootUser, common.UserStatusEnabled, nil, ""},
		{"root-turned-off", common.RoleRootUser, common.UserStatusEnabled, &off, ""},
		{"admin-never-chose", common.RoleAdminUser, common.UserStatusEnabled, nil, ""},
		{"admin-turned-on", common.RoleAdminUser, common.UserStatusEnabled, &on, "zhCN"},
		{"disabled-admin-turned-on", common.RoleAdminUser, common.UserStatusDisabled, &on, ""},
		{"user-with-switch-stored-on", common.RoleCommonUser, common.UserStatusEnabled, &on, ""},
	} {
		setting, err := common.Marshal(dto.UserSetting{
			NotifyType:           dto.NotifyTypeWebhook,
			WebhookUrl:           server.URL + "/" + user.name,
			ChannelNotifyEnabled: user.receives,
			Language:             user.language,
		})
		require.NoError(t, err)
		require.NoError(t, database.Create(&model.User{Username: user.name, Role: user.role, Status: user.status, Setting: string(setting), AffCode: user.name}).Error)
	}
	channel := &model.Channel{Name: "notice-review", Key: "fixture-key", Type: 1, Status: common.ChannelStatusEnabled, Group: "default", Models: "test-model"}
	require.NoError(t, channel.Insert())

	DisableChannel(types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true}, "upstream failed")
	EnableChannel(channel.Id, "", channel.Name)
	NotifyChannelWatchers(dto.NotifyTypeChannelTest, func(lang string) (string, string) {
		return i18n.Translate(lang, i18n.MsgChannelTestCompletedSubject), i18n.Translate(lang, i18n.MsgChannelTestCompletedContent)
	})

	disabledType := formatNotifyType(channel.Id, common.ChannelStatusAutoDisabled)
	enabledType := formatNotifyType(channel.Id, common.ChannelStatusEnabled)
	assert.Equal(t, map[string][]string{
		"root-never-chose": {
			fmt.Sprintf(`%s Channel "notice-review" (#%d) has been disabled`, disabledType, channel.Id),
			fmt.Sprintf(`%s Channel "notice-review" (#%d) has been enabled`, enabledType, channel.Id),
			"channel_test Channel test completed",
		},
		"admin-turned-on": {
			fmt.Sprintf("%s 通道「notice-review」（#%d）已被禁用", disabledType, channel.Id),
			fmt.Sprintf("%s 通道「notice-review」（#%d）已被启用", enabledType, channel.Id),
			"channel_test 通道测试完成",
		},
	}, received)
}

func TestNotificationLanguageOnlyForcesChineseForEmail(t *testing.T) {
	for _, channel := range []string{"", dto.NotifyTypeEmail} {
		for _, saved := range []string{"", "en", "zhTW"} {
			assert.Equal(t, i18n.LangZhCN, notificationLanguage(dto.UserSetting{NotifyType: channel, Language: saved}))
		}
	}
	for _, channel := range []string{dto.NotifyTypeWebhook, dto.NotifyTypeBark, dto.NotifyTypeGotify} {
		assert.Equal(t, "en", notificationLanguage(dto.UserSetting{NotifyType: channel, Language: "en"}))
	}
}

func TestQuotaReminderEmail(t *testing.T) {
	previousName, previousAddress := common.SystemName, system_setting.ServerAddress
	t.Cleanup(func() { common.SystemName, system_setting.ServerAddress = previousName, previousAddress })
	common.SystemName, system_setting.ServerAddress = "AiProxy", "https://example.com/"

	for _, tc := range []struct {
		channel, titleKey, remaining, subject, label, button string
	}{
		{"", i18n.MsgNotifySubscriptionQuotaLowTitle, "＄0.000000", "[AiProxy] 您的订阅额度即将用尽", "剩余订阅额度", "查看订阅与余额"},
		{dto.NotifyTypeEmail, i18n.MsgNotifyQuotaLowTitle, "¥1.234567", "[AiProxy] 您的额度即将用尽", "钱包余额", "前往钱包充值"},
	} {
		t.Run(tc.titleKey, func(t *testing.T) {
			setting := dto.UserSetting{NotifyType: tc.channel, Language: "en"}
			notice, err := quotaReminderNotification(setting, tc.titleKey, tc.remaining)
			require.NoError(t, err)
			assert.Equal(t, dto.NotifyTypeQuotaExceed, notice.Type)
			assert.Equal(t, tc.subject, notice.Title)
			for _, want := range []string{`<html lang="zh-CN">`, "<title>" + tc.subject + "</title>", "账户通知", "<h1", tc.label, tc.remaining, tc.button, "本邮件由 AiProxy 自动发送"} {
				assert.Contains(t, notice.Content, want)
			}
			assert.Equal(t, 2, strings.Count(notice.Content, `href="https://example.com/wallet"`))
			assert.Contains(t, notice.Content, `>https://example.com/wallet</a>`)
			assert.NotContains(t, notice.Content, "充值成功")
			assert.NotContains(t, notice.Content, "quota_email.")
			assert.NotContains(t, notice.Content, "ZgotmplZ")
		})
	}
}

func TestQuotaReminderEmailEscapesTextAndOmitsInvalidLinks(t *testing.T) {
	previousName, previousAddress := common.SystemName, system_setting.ServerAddress
	t.Cleanup(func() { common.SystemName, system_setting.ServerAddress = previousName, previousAddress })
	common.SystemName = "<Brand>\r\nNotice"
	for _, address := range []string{"", "javascript:alert(1)", "https://user@example.com"} {
		system_setting.ServerAddress = address
		notice, err := quotaReminderNotification(dto.UserSetting{}, i18n.MsgNotifyQuotaLowTitle, "<b>1.000000")
		require.NoError(t, err)
		assert.NotContains(t, notice.Title, "\r")
		assert.NotContains(t, notice.Title, "\n")
		assert.Contains(t, notice.Content, "&lt;Brand&gt;")
		assert.Contains(t, notice.Content, "&lt;b&gt;1.000000")
		assert.NotContains(t, notice.Content, "href=")
		assert.NotContains(t, notice.Content, "复制下方链接")
	}
}

func TestQuotaReminderNonEmailPayloads(t *testing.T) {
	previousAddress := system_setting.ServerAddress
	t.Cleanup(func() { system_setting.ServerAddress = previousAddress })
	system_setting.ServerAddress = "https://example.com"
	const title, remaining, link = "Your subscription quota is running low", "$2.50", "https://example.com/wallet"
	for _, tc := range []struct {
		channel, content string
		values           []any
	}{
		{dto.NotifyTypeBark, title + ", remaining quota: $2.50. Please top up soon", []any{title, remaining}},
		{dto.NotifyTypeGotify, title + ". Your remaining quota is $2.50. Please top up soon.", []any{title, remaining}},
		{dto.NotifyTypeWebhook, title + ". Your remaining quota is $2.50. Top up soon to keep using the service.<br/>Top-up link: <a href='" + link + "'>" + link + "</a>", []any{title, remaining, link, link}},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			notice, err := quotaReminderNotification(dto.UserSetting{NotifyType: tc.channel, Language: "en"}, i18n.MsgNotifySubscriptionQuotaLowTitle, remaining)
			require.NoError(t, err)
			assert.Equal(t, dto.NewNotify(dto.NotifyTypeQuotaExceed, title, tc.content, tc.values), notice)
		})
	}
}

func TestCustomerEmailTemplates(t *testing.T) {
	for _, tc := range []struct {
		kind, title, detail, path string
	}{
		{model.EmailSubscriptionPurchased, "订阅套餐购买成功", "购买份数", "/my-wallet?tab=subscription"},
		{model.EmailSubscriptionExpiring, "订阅套餐即将到期", "到期时间", "/my-wallet?tab=subscription"},
		{model.EmailSubscriptionExpired, "订阅套餐已到期", "到期时间", "/my-wallet?tab=subscription"},
		{model.EmailSubscriptionReset, "订阅额度已重置", "重置时间", "/my-wallet?tab=subscription"},
		{model.EmailGiftExpiring, "临时赠送额度即将过期", "$3.50", "/dashboard"},
		{model.EmailReferralCredited, "邀请返利已到账", "待转额度", "/referrals"},
		{model.EmailAccountDisabled, "您的账户已停用", "已停用", ""},
		{model.EmailAccountEnabled, "您的账户已恢复使用", "已恢复", "/dashboard"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			snapshot := model.WalletCreditEmailSnapshot{Kind: tc.kind, SystemName: "AiProxy", SiteURL: "https://example.com/", Amount: "$3.50", PlanTitle: "<b>Plan</b>", Quantity: 2, GrantedAt: 1796365800, ExpiresAt: 1798957800}
			for _, lang := range []string{"zh-CN", "zh-TW", "en"} {
				snapshot.Language = lang
				subject, html, err := renderCustomerEmail(snapshot)
				require.NoError(t, err)
				if lang == "zh-CN" {
					assert.Equal(t, "[AiProxy] "+tc.title, subject)
					assert.Contains(t, html, tc.detail)
				}
				assert.Contains(t, html, "<title>"+subject+"</title>")
				assert.Contains(t, html, "(UTC&#43;8)")
				assert.NotContains(t, html, "customer_email.")
				assert.NotContains(t, html, "ZgotmplZ")
				if tc.path == "" {
					assert.NotContains(t, html, "href=")
				} else {
					assert.Contains(t, html, `href="https://example.com`+tc.path+`"`)
				}
				if strings.HasPrefix(tc.kind, "subscription_") {
					assert.Contains(t, html, "&lt;b&gt;Plan&lt;/b&gt;")
				}
			}
			snapshot.SiteURL = "javascript:alert(1)"
			_, html, err := renderCustomerEmail(snapshot)
			require.NoError(t, err)
			assert.NotContains(t, html, "href=")
		})
	}
}
