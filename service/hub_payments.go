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
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const hubPaymentURL = "https://hub.aiproxycode.com/api/callbacks/newapi"

// Paid orders, not ledger copies, are the durable source. Only the maintenance
// master delivers. Hub deduplicates after restarts, timeouts or a lost ACK.
func StartHubPayments() {
	if !common.IsMasterNode {
		return
	}
	raw, ok := os.LookupEnv("HUB_NEWAPI_WEBHOOK_SECRET")
	if !ok {
		b, _ := os.ReadFile("/data/.payment-secrets/hub-newapi")
		raw = string(b)
	}
	secret := strings.TrimSpace(raw)
	if len(secret) < 32 {
		common.SysLog("Hub payment callbacks disabled: signing key not configured")
		return
	}
	go func() {
		delivered := make(map[string]int64)
		retryAfter := make(map[string]int64)
		for cycle := 0; ; cycle++ {
			now := time.Now().Unix()
			from := now - 3600
			// Revisit the entire retry window after restarts and hourly. The Hub
			// reconciliation job can also replay any older interval via the same API.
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
			records, err := model.ReadHubPayments(from, now+1)
			if err != nil {
				common.SysError("Hub payment scan failed")
			} else {
				failures := 0
				for _, record := range records {
					if delivered[record.OrderID] != 0 || retryAfter[record.OrderID] > now {
						continue
					}
					if err := sendHubPayment(context.Background(), hubPaymentURL, secret, record); err != nil {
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
					common.SysError("Hub payment delivery incomplete; pending receipts will retry")
				}
			}
			time.Sleep(15 * time.Second)
		}
	}()
}

func sendHubPayment(ctx context.Context, url, secret string, event model.HubPayment) error {
	body, err := common.Marshal(event)
	if err != nil {
		return err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "\n"))
	_, _ = mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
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
	var ack struct {
		Success bool `json:"success"`
		Data    struct {
			Added *bool `json:"added"`
		} `json:"data"`
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || resp.StatusCode != http.StatusOK || len(b) > 16384 || common.Unmarshal(b, &ack) != nil || !ack.Success || ack.Data.Added == nil {
		return errors.New("Hub did not acknowledge payment")
	}
	return nil
}
