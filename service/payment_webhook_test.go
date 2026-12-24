package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaymentWebhookSignedDelivery(t *testing.T) {
	const secret = "local-disposable-test-key-only"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST", r.Method)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(r.Header.Get("X-NewAPI-Timestamp") + "\n"))
		_, _ = mac.Write(body)
		assert.Equal(t, hex.EncodeToString(mac.Sum(nil)), r.Header.Get("X-NewAPI-Signature"))
		switch r.URL.Path {
		case "/replay":
			_, _ = io.WriteString(w, `{"success":true,"data":{"added":false}}`)
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/ok":
			_, _ = io.WriteString(w, `{"success":true}`)
		case "/redirect":
			http.Redirect(w, r, "/replay", 307)
		default:
			_, _ = io.WriteString(w, `{"success":false}`)
		}
	}))
	defer server.Close()
	send := func(path string) error {
		return sendPaymentWebhook(context.Background(), server.URL+path, secret, model.PaymentReceipt{OrderID: "order", AmountCents: 123})
	}
	require.NoError(t, send("/replay"))
	require.NoError(t, send("/empty"))
	require.NoError(t, send("/ok"))
	require.Error(t, send("/redirect"))
	require.Error(t, send("/bad"))
}

func TestPaymentWebhookConfiguration(t *testing.T) {
	dir := t.TempDir()
	endpoint, secret, err := loadPaymentWebhook(dir)
	require.NoError(t, err)
	require.Empty(t, endpoint)
	require.Empty(t, secret)
	destination := filepath.Join(dir, "payment-webhook.url")
	key := filepath.Join(dir, "payment-webhook.secret")
	const valid = "https://example.invalid/paid"
	require.NoError(t, os.WriteFile(destination, []byte(valid+"\n"), 0600))
	_, _, err = loadPaymentWebhook(dir)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(key, []byte("short"), 0600))
	_, _, err = loadPaymentWebhook(dir)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(key, []byte(strings.Repeat("x", 64)+"\n"), 0600))
	endpoint, secret, err = loadPaymentWebhook(dir)
	require.NoError(t, err)
	require.Equal(t, valid, endpoint)
	require.Len(t, secret, 64)
	for _, invalid := range []string{"", "http://example.invalid/paid", "https:///paid", "https://user@example.invalid/paid", valid + "?q=1", valid + "#frag"} {
		require.NoError(t, os.WriteFile(destination, []byte(invalid), 0600))
		_, _, err := loadPaymentWebhook(dir)
		require.Error(t, err)
	}
}

func TestPaymentWebhookPacesReplayIncludingRejectedAttempts(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	send := newPaymentWebhookSender(server.URL, strings.Repeat("x", 32))
	start := time.Now()
	require.Error(t, send(model.PaymentReceipt{OrderID: "first"}))
	require.NoError(t, send(model.PaymentReceipt{OrderID: "second"}))
	require.NoError(t, send(model.PaymentReceipt{OrderID: "third"}))
	require.GreaterOrEqual(t, time.Since(start), 200*time.Millisecond)
}
