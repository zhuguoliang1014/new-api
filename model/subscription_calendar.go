package model

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// SubscriptionHolidayTimezone is independent of both the server and browser time zones.
var SubscriptionHolidayTimezone = time.FixedZone("Asia/Shanghai", 8*60*60)

// Each immutable schedule is keyed by the year of the State Council notice.
// The freeze transaction reads only memory, even if both calendar sources are offline.
var subscriptionHolidays = struct {
	sync.RWMutex
	years map[int]map[string]bool
}{years: make(map[int]map[string]bool)}

// LoadSubscriptionHolidayCalendar validates both downloaded and cached holiday-cn
// schedules before replacing a whole year. Never publish a partially decoded calendar.
func LoadSubscriptionHolidayCalendar(year int, raw []byte) error {
	var schedule struct {
		Year   int      `json:"year"`
		Papers []string `json:"papers"`
		Days   []struct {
			Date string `json:"date"`
			Name string `json:"name"`
			Off  *bool  `json:"isOffDay"`
		} `json:"days"`
	}
	if err := common.Unmarshal(raw, &schedule); err != nil {
		return err
	}
	if schedule.Year != year || len(schedule.Papers) == 0 || len(schedule.Days) > 90 {
		return errors.New("invalid holiday calendar year, notices or day count")
	}
	for _, paper := range schedule.Papers {
		u, err := url.Parse(paper)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || (u.Hostname() != "www.gov.cn" && u.Hostname() != "gov.cn") || u.Path == "" {
			return errors.New("invalid State Council holiday notice")
		}
	}
	days := make(map[string]bool, len(schedule.Days))
	var breaks []string
	for _, d := range schedule.Days {
		day, err := time.Parse(time.DateOnly, d.Date)
		if err != nil || (day.Year() != year && !(day.Year() == year-1 && day.Month() == time.December)) || d.Off == nil || d.Name == "" {
			return errors.New("invalid holiday calendar date or status")
		}
		if _, exists := days[d.Date]; exists {
			return errors.New("duplicate holiday calendar date")
		}
		days[d.Date] = *d.Off
		if *d.Off {
			breaks = append(breaks, d.Name)
		}
	}
	// An unpublished year or a partial response must not turn holidays into paid days.
	// A single break can combine two holidays (e.g. 国庆节、中秋节).
	names := strings.Join(breaks, ",")
	for _, name := range []string{"元旦", "春节", "清明", "劳动", "端午", "中秋", "国庆"} {
		if !strings.Contains(names, name) {
			return fmt.Errorf("missing holiday break %s", name)
		}
	}
	for _, md := range []string{"01-01", "05-01", "10-01"} {
		if !days[fmt.Sprintf("%04d-%s", year, md)] {
			return fmt.Errorf("missing fixed holiday %s", md)
		}
	}
	subscriptionHolidays.Lock()
	subscriptionHolidays.years[year] = days
	subscriptionHolidays.Unlock()
	return nil
}

// GetSubscriptionFreezePolicy never accepts a client date. A New Year's break can
// start in December, so the following year's notice takes priority for those days.
func GetSubscriptionFreezePolicy(now int64) SubscriptionFreezePolicy {
	day := time.Unix(now, 0).In(SubscriptionHolidayTimezone)
	date := day.Format(time.DateOnly)
	subscriptionHolidays.RLock()
	defer subscriptionHolidays.RUnlock()
	days, known := subscriptionHolidays.years[day.Year()]
	free := days[date]
	if day.Month() == time.December {
		next := subscriptionHolidays.years[day.Year()+1]
		if off, listed := next[date]; listed {
			free, known = off, true
		} else if next == nil && day.Day() >= 25 && !free {
			// Don't charge during the last week without the next New Year's schedule.
			known = false
		}
	}
	return SubscriptionFreezePolicy{Allowed: free, CalendarAvailable: known, Date: date, ServerTime: now}
}
