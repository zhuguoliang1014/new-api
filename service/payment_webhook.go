package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// The operator supplies a destination and a separate signing key. Without a
// destination there is no delivery worker and no periodic order scan.
func loadPaymentWebhook(dir string) (endpoint, secret string, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, "payment-webhook.url"))
	if errors.Is(err, os.ErrNotExist) {
		return "", "", nil
	}
	endpoint = strings.TrimSpace(string(raw))
	u, parseErr := url.Parse(endpoint)
	if err != nil || parseErr != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", "", errors.New("invalid payment webhook destination")
	}
	key, err := os.ReadFile(filepath.Join(dir, "payment-webhook.secret"))
	secret = strings.TrimSpace(string(key))
	if err != nil || len(secret) < 32 {
		return "", "", errors.New("invalid payment webhook signing key")
	}
	return endpoint, secret, nil
}

// Only the maintenance master delivers. Receivers must deduplicate by order ID
// after restarts, timeouts or a lost acknowledgment.
func StartPaymentWebhook() {
	if !common.IsMasterNode {
		return
	}
	endpoint, secret, err := loadPaymentWebhook("/data/.payment-secrets")
	if err != nil {
		common.SysError(common.LogText("Invalid payment webhook configuration"))
		return
	}
	if endpoint == "" {
		return
	}
	go func() {
		send := newPaymentWebhookSender(endpoint, secret)
		delivered := make(map[string]int64)
		retryAfter := make(map[string]int64)
		for cycle := 0; ; cycle++ {
			now := time.Now().Unix()
			from := now - 3600
			// Revisit the entire retry window after restarts and hourly.
			if cycle%240 == 0 {
				from = now - 7*86400
				for id, until := range retryAfter {
					if until <= now {
						delete(retryAfter, id)
					}
				}
				for id, paid := range delivered {
					if paid < from {
						delete(delivered, id)
					}
				}
			}
			records, err := model.ReadFinancePayments(from, now+1)
			if err != nil {
				common.SysError(common.LogText("Payment webhook order scan failed"))
			} else {
				failures := 0
				for _, record := range records {
					if delivered[record.OrderID] != 0 || retryAfter[record.OrderID] > now {
						continue
					}
					if err := send(record); err != nil {
						retryAfter[record.OrderID] = now + 300
						failures++
						if failures >= 5 {
							break
						}
						continue
					}
					delete(retryAfter, record.OrderID)
					delivered[record.OrderID] = record.PaidAt
				}
				if failures > 0 {
					common.SysError(common.LogText("Payment webhook delivery failed and will retry"))
				}
			}
			time.Sleep(15 * time.Second)
		}
	}()
}

// The single delivery worker can replay a week of receipts at startup. Space
// attempts without delaying the first receipt or any payment request handler.
func newPaymentWebhookSender(endpoint, secret string) func(model.PaymentReceipt) error {
	var next time.Time
	return func(record model.PaymentReceipt) error {
		time.Sleep(time.Until(next))
		next = time.Now().Add(100 * time.Millisecond)
		return sendPaymentWebhook(context.Background(), endpoint, secret, record)
	}
}

func sendPaymentWebhook(ctx context.Context, endpoint, secret string, event model.PaymentReceipt) error {
	body, err := common.Marshal(event)
	if err != nil {
		return err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "\n"))
	_, _ = mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-NewAPI-Timestamp", timestamp)
	req.Header.Set("X-NewAPI-Signature", hex.EncodeToString(mac.Sum(nil)))
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	var ack struct {
		Success bool `json:"success"`
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || resp.StatusCode != http.StatusOK || len(b) > 16384 || common.Unmarshal(b, &ack) != nil || !ack.Success {
		return errors.New("payment webhook not acknowledged")
	}
	return nil
}
