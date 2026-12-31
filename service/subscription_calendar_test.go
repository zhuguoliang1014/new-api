package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type holidayTransport func(*http.Request) (*http.Response, error)

func (f holidayTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSubscriptionCalendarSync(t *testing.T) {
	ctx := context.Background()
	fixture, err := os.ReadFile("../model/testdata/holiday-cn/2027.json")
	require.NoError(t, err)
	calendar := func(year int) string { return strings.ReplaceAll(string(fixture), "2027", fmt.Sprint(year)) }
	server := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = cache.Close() })
	// The primary returns a partial document. The mirror has published both
	// years. After the switch to January neither source can be reached.
	offline := false
	transport := holidayTransport(func(req *http.Request) (*http.Response, error) {
		if offline {
			return nil, fmt.Errorf("offline")
		}
		body := `{}`
		if req.URL.Hostname() == "cdn.jsdelivr.net" {
			if strings.HasSuffix(req.URL.Path, "/2090.json") {
				body = calendar(2090)
			}
			if strings.HasSuffix(req.URL.Path, "/2091.json") {
				body = calendar(2091)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s := holidayCalendarSync{client: &http.Client{Transport: transport}, cache: cache}
	jan := time.Date(2091, 1, 1, 0, 0, 0, 0, model.SubscriptionHolidayTimezone)
	require.True(t, s.sync(ctx, jan.Add(-time.Minute)))
	assert.True(t, model.GetSubscriptionFreezePolicy(jan.Add(-time.Second).Unix()).CalendarAvailable)
	assert.False(t, model.GetSubscriptionFreezePolicy(jan.Add(-time.Second).Unix()).Allowed)
	assert.True(t, model.GetSubscriptionFreezePolicy(jan.Unix()).Allowed)
	saved, err := server.Get(holidayCacheKey(2091))
	require.NoError(t, err)
	assert.Equal(t, calendar(2091), saved)
	offline = true
	require.False(t, s.sync(ctx, jan), "request an early retry on failure")
	assert.True(t, model.GetSubscriptionFreezePolicy(jan.Unix()).Allowed)
	// A cold year, known only to Redis, is usable even on an offline restart.
	require.NoError(t, server.Set(holidayCacheKey(2092), calendar(2092)))
	next := jan.AddDate(1, 0, 0)
	require.False(t, s.sync(ctx, next))
	assert.True(t, model.GetSubscriptionFreezePolicy(next.Unix()).Allowed)
	assert.False(t, model.GetSubscriptionFreezePolicy(next.AddDate(0, 0, 30).Unix()).Allowed)
	require.NoError(t, server.Set(holidayCacheKey(2092), `{"year":2092,"days":[]}`))
	require.False(t, s.sync(ctx, next))
	assert.True(t, model.GetSubscriptionFreezePolicy(next.Unix()).Allowed)
}
