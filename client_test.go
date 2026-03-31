package orbitalpay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestComputeHMAC(t *testing.T) {
	sig := computeHMAC("test_secret", "opw_123", "session", 1710847200)
	if sig == "" {
		t.Fatal("expected non-empty signature")
	}
	// Deterministic
	sig2 := computeHMAC("test_secret", "opw_123", "session", 1710847200)
	if sig != sig2 {
		t.Fatal("expected deterministic signature")
	}
	// Different secret → different signature
	sig3 := computeHMAC("other_secret", "opw_123", "session", 1710847200)
	if sig == sig3 {
		t.Fatal("different secrets should produce different signatures")
	}
}

func TestGetWalletStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.Header.Get("X-Device-Token") != "opd_test" {
			t.Error("expected X-Device-Token header")
		}
		json.NewEncoder(w).Encode(WalletStatus{
			ID:               "opw_123",
			BalanceUSD:       "10.500000",
			BalanceMicros:    10500000,
			Currency:         "USD",
			Status:           "active",
			DailyLimitMicros: 5000000,
			SpentTodayMicros: 2500000,
		})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "opw_123", "test_secret", "opd_test")
	c.http = srv.Client()

	wallet, err := c.GetWalletStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wallet.ID != "opw_123" {
		t.Errorf("expected wallet ID opw_123, got %q", wallet.ID)
	}
	if wallet.BalanceMicros != 10500000 {
		t.Errorf("expected balance 10500000, got %d", wallet.BalanceMicros)
	}
	if wallet.DailyRemaining() != 2500000 {
		t.Errorf("expected daily remaining 2500000, got %d", wallet.DailyRemaining())
	}
}

func TestPaySuccess(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case r.URL.Path == "/v1/auth/permit":
			json.NewEncoder(w).Encode(PermitResponse{
				Permit:    "opp_session_test",
				ExpiresAt: "2099-01-01T00:00:00Z",
				Scope:     "session",
			})
		case r.URL.Path == "/v1/payments/pay":
			if r.Header.Get("Authorization") != "Bearer opp_session_test" {
				t.Error("expected permit in Authorization header")
			}
			var req PayRequest
			json.NewDecoder(r.Body).Decode(&req)
			if req.ToWalletID != "opw_recipient" {
				t.Errorf("expected to_wallet_id opw_recipient, got %q", req.ToWalletID)
			}
			if req.IdempotencyKey == "" {
				t.Error("expected idempotency key")
			}
			json.NewEncoder(w).Encode(PaymentReceipt{
				LedgerEntryID: 42,
				FromWalletID:  "opw_123",
				ToWalletID:    "opw_recipient",
				AmountUSD:     "0.000300",
				AmountMicros:  300,
			})
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "opw_123", "test_secret", "opd_test")
	c.http = srv.Client()

	result, err := c.Pay(context.Background(), "opw_recipient", "0.000300", "idem-1", "test payment")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Completed {
		t.Fatal("expected completed payment")
	}
	if result.Receipt.LedgerEntryID != 42 {
		t.Errorf("expected ledger entry 42, got %d", result.Receipt.LedgerEntryID)
	}
}

func TestPayPendingApproval(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/permit":
			json.NewEncoder(w).Encode(PermitResponse{
				Permit:    "opp_session_test",
				ExpiresAt: "2099-01-01T00:00:00Z",
			})
		case r.URL.Path == "/v1/payments/pay":
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(PendingApproval{
				Status:     "pending_approval",
				ApprovalID: "opa_456",
				PaymentID:  "opp_789",
				Message:    "Payment requires owner approval.",
			})
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "opw_123", "test_secret", "opd_test")
	c.http = srv.Client()

	result, err := c.Pay(context.Background(), "opw_recipient", "100.000000", "idem-2", "large purchase")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Completed {
		t.Fatal("expected pending approval, not completed")
	}
	if result.PendingApproval.ApprovalID != "opa_456" {
		t.Errorf("expected approval ID opa_456, got %q", result.PendingApproval.ApprovalID)
	}
}

func TestPayInsufficientBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/permit":
			json.NewEncoder(w).Encode(PermitResponse{
				Permit:    "opp_session_test",
				ExpiresAt: "2099-01-01T00:00:00Z",
			})
		case r.URL.Path == "/v1/payments/pay":
			w.WriteHeader(http.StatusPaymentRequired)
			json.NewEncoder(w).Encode(APIError{
				Detail:    "insufficient balance",
				ErrorCode: "INSUFFICIENT_BALANCE",
			})
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "opw_123", "test_secret", "opd_test")
	c.http = srv.Client()

	_, err := c.Pay(context.Background(), "opw_recipient", "999999.000000", "idem-3", "too much")
	if err == nil {
		t.Fatal("expected error for insufficient balance")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.ErrorCode != "INSUFFICIENT_BALANCE" {
		t.Errorf("expected INSUFFICIENT_BALANCE, got %q", apiErr.ErrorCode)
	}
}

func TestGetHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/permit":
			json.NewEncoder(w).Encode(PermitResponse{
				Permit:    "opp_session_test",
				ExpiresAt: "2099-01-01T00:00:00Z",
			})
		case r.URL.Path == "/v1/payments/history":
			if r.URL.Query().Get("limit") != "10" {
				t.Errorf("expected limit=10, got %q", r.URL.Query().Get("limit"))
			}
			json.NewEncoder(w).Encode(HistoryResponse{
				Items: []LedgerEntry{
					{ID: 1, EntryType: "transfer", AmountMicros: 300, Description: "USB cable"},
					{ID: 2, EntryType: "transfer", AmountMicros: 5000, Description: "headphones"},
				},
				Total:  2,
				Limit:  10,
				Offset: 0,
			})
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "opw_123", "test_secret", "opd_test")
	c.http = srv.Client()

	history, err := c.GetHistory(context.Background(), 10, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(history.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(history.Items))
	}
	if history.Items[0].Description != "USB cable" {
		t.Errorf("unexpected description: %q", history.Items[0].Description)
	}
}

func TestPermitCaching(t *testing.T) {
	permitCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/permit":
			permitCalls++
			json.NewEncoder(w).Encode(PermitResponse{
				Permit:    "opp_session_cached",
				ExpiresAt: "2099-01-01T00:00:00Z",
			})
		case r.URL.Path == "/v1/payments/balance":
			json.NewEncoder(w).Encode(WalletStatus{BalanceMicros: 100})
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "opw_123", "test_secret", "opd_test")
	c.http = srv.Client()

	// Two calls should only mint one permit (cached)
	c.GetBalance(context.Background())
	c.GetBalance(context.Background())

	if permitCalls != 1 {
		t.Errorf("expected 1 permit mint call (cached), got %d", permitCalls)
	}
}

func TestDailyRemaining(t *testing.T) {
	tests := []struct {
		name     string
		wallet   WalletStatus
		expected int64
	}{
		{"no limit", WalletStatus{BalanceMicros: 1000000, DailyLimitMicros: 0}, 1000000},
		{"under limit", WalletStatus{DailyLimitMicros: 5000000, SpentTodayMicros: 2000000}, 3000000},
		{"at limit", WalletStatus{DailyLimitMicros: 5000000, SpentTodayMicros: 5000000}, 0},
		{"over limit", WalletStatus{DailyLimitMicros: 5000000, SpentTodayMicros: 6000000}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.wallet.DailyRemaining(); got != tt.expected {
				t.Errorf("DailyRemaining() = %d, want %d", got, tt.expected)
			}
		})
	}
}
