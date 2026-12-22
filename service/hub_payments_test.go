package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHubSignedPaymentAndAcknowledgement(t *testing.T) {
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
		case "/redirect":
			http.Redirect(w, r, "/replay", 307)
		default:
			_, _ = io.WriteString(w, `{"success":true}`)
		}
	}))
	defer server.Close()
	send := func(path string) error {
		return sendHubPayment(context.Background(), server.URL+path, secret, model.HubPayment{OrderID: "order", AmountCents: 123})
	}
	require.NoError(t, send("/replay"))
	require.Error(t, send("/redirect"))
	require.Error(t, send("/bad"))
}
