package model

import (
	"cmp"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"gorm.io/gorm/clause"
)

type DesktopRoute struct {
	Group     string                  `json:"group"`
	Model     string                  `json:"model"`
	Protocols []constant.EndpointType `json:"protocols"`
}

// Use the intersection across all enabled candidates, including failover
// channels. The app must not select a route that only works intermittently.
func DesktopModelRoutes(abilities []AbilityWithChannel) []DesktopRoute {
	configs := loadPricingAdvancedCustomConfigs(abilities)
	type routeKey struct{ group, model string }
	byRoute := make(map[routeKey][]constant.EndpointType)
	for _, a := range abilities {
		key := routeKey{a.Group, a.Model}
		available := getPricingEndpointTypesForAbility(a, configs)
		supported, exists := byRoute[key]
		if !exists {
			supported = []constant.EndpointType{constant.EndpointTypeOpenAIResponse, constant.EndpointTypeAnthropic, constant.EndpointTypeGemini, constant.EndpointTypeOpenAI}
		}
		byRoute[key] = slices.DeleteFunc(supported, func(p constant.EndpointType) bool { return !slices.Contains(available, p) })
	}
	routes := make([]DesktopRoute, 0, len(byRoute))
	for name, protocols := range byRoute {
		if len(protocols) > 0 {
			routes = append(routes, DesktopRoute{name.group, name.model, protocols})
		}
	}
	slices.SortFunc(routes, func(a, b DesktopRoute) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.Group, b.Group))
	})
	return routes
}

// Restrict the query before loading any channel-specific endpoint configuration.
func DesktopAbilities(groups []string) ([]AbilityWithChannel, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	values := make([]any, len(groups))
	for i, g := range groups {
		values[i] = g
	}
	var abilities []AbilityWithChannel
	err := DB.Table("abilities").Select("abilities.*, channels.type as channel_type").
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Where("abilities.enabled = ? AND channels.status = ?", true, common.ChannelStatusEnabled).
		Where(clause.IN{Column: clause.Column{Table: "abilities", Name: "group"}, Values: values}).
		Scan(&abilities).Error
	return abilities, err
}
