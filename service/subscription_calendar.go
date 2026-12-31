package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/go-redis/redis/v8"
)

// holiday-cn tracks State Council notices. Only these fixed HTTPS endpoints are
// contacted, never a URL from the downloaded document or from a user request.
var holidaySources = [...]string{
	"https://raw.githubusercontent.com/NateScarlet/holiday-cn/master/%d.json",
	"https://cdn.jsdelivr.net/gh/NateScarlet/holiday-cn@master/%d.json",
}

type holidayCalendarSync struct {
	client *http.Client
	cache  *redis.Client
}

// StartSubscriptionHolidaySync runs on every API node. Prime both years from
// shared storage before fetching updates, so an outage won't erase a known year.
func StartSubscriptionHolidaySync() {
	s := holidayCalendarSync{client: &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if common.RedisEnabled {
		s.cache = common.RDB
	}
	gopool.Go(func() {
		ctx := context.Background()
		for {
			now := time.Now().In(model.SubscriptionHolidayTimezone)
			next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
			if s.sync(ctx, now) {
				policy := model.GetSubscriptionFreezePolicy(time.Now().Unix())
				logger.LogInfo(ctx, common.LogText("subscription holiday calendar synced: date=%s, available=%t, free_freeze=%t", policy.Date, policy.CalendarAvailable, policy.Allowed))
			} else if retry := now.Add(5 * time.Minute); retry.Before(next) {
				next = retry
			}
			time.Sleep(time.Until(next))
		}
	})
}

func holidayCacheKey(year int) string { return fmt.Sprintf("subscription:holiday-cn:v1:%d", year) }

func (s holidayCalendarSync) sync(ctx context.Context, now time.Time) bool {
	years := []int{now.Year()}
	// Annual arrangements are published in advance. Check through December even
	// when the next notice is not available yet, without relying on a restart.
	if now.Month() >= time.October {
		years = append(years, now.Year()+1)
	}
	if s.cache != nil {
		for _, year := range years {
			cacheCtx, cancel := context.WithTimeout(ctx, time.Second)
			raw, err := s.cache.Get(cacheCtx, holidayCacheKey(year)).Bytes()
			cancel()
			if err == nil {
				err = model.LoadSubscriptionHolidayCalendar(year, raw)
			}
			if err != nil && !errors.Is(err, redis.Nil) {
				logger.LogWarn(ctx, common.LogText("could not restore holiday calendar for %d: %v", year, err))
			}
		}
	}
	ok := true
	for _, year := range years {
		if err := s.refresh(ctx, year); err != nil {
			if year == now.Year() || now.Month() == time.December {
				logger.LogWarn(ctx, common.LogText("holiday calendar refresh failed for %d: %v", year, err))
				ok = false
			}
		}
	}
	return ok
}

func (s holidayCalendarSync) refresh(ctx context.Context, year int) error {
	var lastErr error
	for _, source := range holidaySources {
		raw, err := s.download(ctx, fmt.Sprintf(source, year))
		if err == nil {
			err = model.LoadSubscriptionHolidayCalendar(year, raw)
		}
		if err != nil {
			lastErr = err
			continue
		}
		if s.cache != nil {
			cacheCtx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			if err := s.cache.Set(cacheCtx, holidayCacheKey(year), raw, 2*365*24*time.Hour).Err(); err != nil {
				logger.LogWarn(ctx, common.LogText("could not cache holiday calendar for %d: %v", year, err))
			}
		}
		return nil
	}
	return lastErr
}

func (s holidayCalendarSync) download(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("holiday calendar HTTP %d", res.StatusCode)
	}
	const maxBytes = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if len(raw) > maxBytes {
		return nil, errors.New("holiday calendar too large")
	}
	return raw, err
}
