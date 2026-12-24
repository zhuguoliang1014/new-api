package operation_setting

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
)

const RechargeCampaignOptionKey = "RechargeCampaign"

// The whole campaign is one option, so a checkout never combines a new time
// window with tiers from the previous promotion. Times are Unix seconds.
type RechargeCampaign struct {
	Enabled                 bool           `json:"enabled"`
	Fiat                    bool           `json:"fiat"`
	USDT                    bool           `json:"usdt"`
	StartsAt                int64          `json:"starts_at"`
	EndsAt                  int64          `json:"ends_at"`
	SubscriptionFreezeCards int            `json:"subscription_freeze_cards,omitempty"`
	Tiers                   []RechargeTier `json:"tiers"`
}

type RechargeTier struct {
	MinAmount    float64 `json:"min_amount"`
	BonusPercent float64 `json:"bonus_percent"`
}

// A missing threshold must never turn into a catch-all 0 CNY tier.
func (t *RechargeTier) UnmarshalJSON(data []byte) error {
	var input struct {
		MinAmount    *float64 `json:"min_amount"`
		BonusPercent *float64 `json:"bonus_percent"`
	}
	if err := common.Unmarshal(data, &input); err != nil {
		return err
	}
	if input.MinAmount == nil || input.BonusPercent == nil {
		return invalidRechargeCampaign()
	}
	*t = RechargeTier{MinAmount: *input.MinAmount, BonusPercent: *input.BonusPercent}
	return nil
}

func invalidRechargeCampaign() error {
	return common.NewMessage("Invalid recharge campaign. Check the dates, payment methods and bonus tiers.")
}

func ParseRechargeCampaign(value string) (RechargeCampaign, error) {
	var c *RechargeCampaign
	if len(value) > 8192 || common.UnmarshalJsonStr(value, &c) != nil || c == nil {
		return RechargeCampaign{}, invalidRechargeCampaign()
	}
	const maxUnixSeconds = 253402300799
	if c.StartsAt < 0 || c.EndsAt < 0 || c.StartsAt > maxUnixSeconds || c.EndsAt > maxUnixSeconds ||
		(c.EndsAt != 0 && c.EndsAt <= c.StartsAt) || len(c.Tiers) > 20 ||
		c.SubscriptionFreezeCards < 0 || c.SubscriptionFreezeCards > 1000000 ||
		(c.Enabled && (len(c.Tiers) == 0 || (!c.Fiat && !c.USDT))) {
		return RechargeCampaign{}, invalidRechargeCampaign()
	}
	previous := -1.0
	for _, t := range c.Tiers {
		if t.MinAmount <= previous || t.MinAmount > 1e10 || t.MinAmount < 0 || t.BonusPercent < 0 || t.BonusPercent > 100 ||
			!validRechargePrecision(t.MinAmount) || !validRechargePrecision(t.BonusPercent) {
			return RechargeCampaign{}, invalidRechargeCampaign()
		}
		previous = t.MinAmount
	}
	return *c, nil
}

func validRechargePrecision(n float64) bool {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return false
	}
	d := decimal.NewFromFloat(n)
	return d.Equal(d.Round(2))
}

// RechargeCampaignAt returns only an active campaign, plus the seconds until
// the next change. The wallet can refresh on schedule without polling.
func RechargeCampaignAt(now int64) (RechargeCampaign, int64) {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[RechargeCampaignOptionKey]
	confirmed := IsPaymentComplianceConfirmed()
	common.OptionMapRWMutex.RUnlock()
	if raw == "" || raw == "{}" || !confirmed {
		return RechargeCampaign{}, 0
	}
	c, err := ParseRechargeCampaign(raw)
	if err != nil || !c.Enabled || (c.EndsAt != 0 && now >= c.EndsAt) {
		return RechargeCampaign{}, 0
	}
	if now < c.StartsAt {
		return RechargeCampaign{}, c.StartsAt - now
	}
	return c, max(c.EndsAt-now, 0)
}

func ActiveRechargeCampaign(now int64) RechargeCampaign {
	c, _ := RechargeCampaignAt(now)
	return c
}

// Percent uses the highest inclusive CNY threshold. No progressive splitting.
func (c RechargeCampaign) Percent(cny decimal.Decimal) float64 {
	if !c.Enabled || !cny.IsPositive() {
		return 0
	}
	for i := len(c.Tiers) - 1; i >= 0; i-- {
		if cny.GreaterThanOrEqual(decimal.NewFromFloat(c.Tiers[i].MinAmount)) {
			return c.Tiers[i].BonusPercent
		}
	}
	return 0
}
