package orbitalpay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Client is a Go HTTP client for the OrbitalPay REST API.
// Authentication uses HMAC permit tokens minted from the wallet secret.
type Client struct {
	baseURL      string
	walletID     string
	walletSecret string
	deviceToken  string // X-Device-Token for owner-level ops
	http         *http.Client

	// Cached permit
	permit    string
	permitExp time.Time
}

func NewClient(baseURL, walletID, walletSecret, deviceToken string) *Client {
	return &Client{
		baseURL:      baseURL,
		walletID:     walletID,
		walletSecret: walletSecret,
		deviceToken:  deviceToken,
		http:         &http.Client{Timeout: 30 * time.Second},
	}
}

// GetWalletStatus returns the current wallet state (balance, daily limit, etc.).
func (c *Client) GetWalletStatus(ctx context.Context) (*WalletStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/wallets/"+c.walletID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Device-Token", c.deviceToken)

	var wallet WalletStatus
	if err := c.doJSON(req, &wallet); err != nil {
		return nil, fmt.Errorf("get wallet status: %w", err)
	}
	return &wallet, nil
}

// Pay executes a payment from this wallet to a recipient wallet.
// Returns PayResult which indicates either completed (200) or pending approval (202).
func (c *Client) Pay(ctx context.Context, toWalletID, amountUSD, idempotencyKey, description string) (*PayResult, error) {
	permit, err := c.ensurePermit(ctx, "session")
	if err != nil {
		return nil, fmt.Errorf("mint permit: %w", err)
	}

	body := PayRequest{
		ToWalletID:     toWalletID,
		AmountUSD:      amountUSD,
		IdempotencyKey: idempotencyKey,
		Description:    description,
	}
	payload, _ := json.Marshal(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/payments/pay", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+permit)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		var receipt PaymentReceipt
		if err := json.Unmarshal(respBody, &receipt); err != nil {
			return nil, fmt.Errorf("unmarshal receipt: %w", err)
		}
		return &PayResult{Completed: true, Receipt: &receipt}, nil

	case http.StatusAccepted:
		var pending PendingApproval
		if err := json.Unmarshal(respBody, &pending); err != nil {
			return nil, fmt.Errorf("unmarshal pending: %w", err)
		}
		return &PayResult{Completed: false, PendingApproval: &pending}, nil

	case http.StatusPaymentRequired:
		var apiErr APIError
		json.Unmarshal(respBody, &apiErr)
		return nil, &apiErr

	default:
		var apiErr APIError
		if json.Unmarshal(respBody, &apiErr) == nil && apiErr.ErrorCode != "" {
			return nil, &apiErr
		}
		return nil, fmt.Errorf("pay: HTTP %d: %s", resp.StatusCode, string(respBody))
	}
}

// GetBalance returns just the wallet balance (convenience endpoint).
func (c *Client) GetBalance(ctx context.Context) (*WalletStatus, error) {
	permit, err := c.ensurePermit(ctx, "session")
	if err != nil {
		return nil, fmt.Errorf("mint permit: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/payments/balance", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+permit)

	var wallet WalletStatus
	if err := c.doJSON(req, &wallet); err != nil {
		return nil, fmt.Errorf("get balance: %w", err)
	}
	return &wallet, nil
}

// GetHistory returns paginated transaction history.
func (c *Client) GetHistory(ctx context.Context, limit, offset int) (*HistoryResponse, error) {
	permit, err := c.ensurePermit(ctx, "session")
	if err != nil {
		return nil, fmt.Errorf("mint permit: %w", err)
	}

	url := fmt.Sprintf("%s/v1/payments/history?limit=%d&offset=%d", c.baseURL, limit, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+permit)

	var history HistoryResponse
	if err := c.doJSON(req, &history); err != nil {
		return nil, fmt.Errorf("get history: %w", err)
	}
	return &history, nil
}

// ensurePermit returns a valid session permit, minting a new one if needed.
func (c *Client) ensurePermit(ctx context.Context, scope string) (string, error) {
	if c.permit != "" && time.Now().Before(c.permitExp.Add(-10*time.Second)) {
		return c.permit, nil
	}

	ts := time.Now().Unix()
	sig := computeHMAC(c.walletSecret, c.walletID, scope, ts)

	body := PermitRequest{
		WalletID:  c.walletID,
		Scope:     scope,
		Timestamp: ts,
		Signature: sig,
	}
	payload, _ := json.Marshal(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/auth/permit", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	var permitResp PermitResponse
	if err := c.doJSON(req, &permitResp); err != nil {
		return "", fmt.Errorf("mint permit: %w", err)
	}

	c.permit = permitResp.Permit
	// Parse expiry; default to 4 minutes if parsing fails
	if t, err := time.Parse(time.RFC3339, permitResp.ExpiresAt); err == nil {
		c.permitExp = t
	} else {
		c.permitExp = time.Now().Add(4 * time.Minute)
	}

	return c.permit, nil
}

// computeHMAC computes the HMAC-SHA256 signature for permit minting.
// Algorithm: HMAC-SHA256(SHA256(walletSecret), "walletID|scope|timestamp")
func computeHMAC(walletSecret, walletID, scope string, timestamp int64) string {
	secretHash := sha256.Sum256([]byte(walletSecret))
	secretHashHex := hex.EncodeToString(secretHash[:])

	message := walletID + "|" + scope + "|" + strconv.FormatInt(timestamp, 10)

	mac := hmac.New(sha256.New, []byte(secretHashHex))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Client) doJSON(req *http.Request, result any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		var apiErr APIError
		if json.Unmarshal(body, &apiErr) == nil && apiErr.ErrorCode != "" {
			return &apiErr
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	return json.Unmarshal(body, result)
}
