package endpoint_setting

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/types"
)

const OptionKey = "EndpointBilling"

type Rule struct {
	Ratio      float64 `json:"ratio"`
	ChangeAt   int64   `json:"change_at,omitempty"`
	AfterRatio float64 `json:"after_ratio,omitempty"`
}

var state = struct {
	sync.RWMutex
	rules map[string]Rule
}{rules: map[string]Rule{}}

func normalizeHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 || strings.ContainsAny(host, "/\\ @\t\r\n") {
		return ""
	}
	return host
}

func parse(value string) (map[string]Rule, error) {
	rules := map[string]Rule{}
	if err := json.Unmarshal([]byte(value), &rules); err != nil {
		return nil, fmt.Errorf("invalid endpoint billing configuration: %w", err)
	}
	for host, rule := range rules {
		if host == "" || normalizeHost(host) != host {
			return nil, fmt.Errorf("endpoint must be a normalized hostname")
		}
		ratios := []float64{rule.Ratio}
		if rule.ChangeAt > 0 {
			ratios = append(ratios, rule.AfterRatio)
		}
		for _, ratio := range ratios {
			if ratio <= 0 || ratio > 100 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
				return nil, fmt.Errorf("endpoint multiplier must be finite, greater than 0 and at most 100")
			}
		}
		if rule.Ratio <= 0 || rule.ChangeAt < 0 {
			return nil, fmt.Errorf("invalid endpoint rate or transition time")
		}
	}
	return rules, nil
}

func Validate(value string) error {
	_, err := parse(value)
	return err
}

func Update(value string) error {
	rules, err := parse(value)
	if err != nil {
		return err
	}
	state.Lock()
	state.rules = rules
	state.Unlock()
	return nil
}

// Resolve uses the HTTP authority, never client-supplied forwarding or price
// headers. Reverse proxies must preserve the validated virtual-host authority.
func Resolve(host string, at time.Time) types.EndpointBilling {
	host = normalizeHost(host)
	result := types.EndpointBilling{Host: host, Ratio: 1}
	state.RLock()
	rule, ok := state.rules[host]
	state.RUnlock()
	if ok {
		result.Ratio = rule.Ratio
		if rule.ChangeAt > 0 && at.Unix() >= rule.ChangeAt {
			result.Ratio = rule.AfterRatio
		}
	}
	return result
}
