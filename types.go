package orbitalpay

// WalletStatus represents the current state of an OrbitalPay wallet.
// All monetary amounts are in microdollars (1 USD = 1,000,000 micros).
type WalletStatus struct {
	ID              string `json:"id"`
	OwnerID         string `json:"owner_id"`
	Label           string `json:"label"`
	BalanceUSD      string `json:"balance_usd"`
	BalanceMicros   int64  `json:"balance_micros"`
	Currency        string `json:"currency"`
	Status          string `json:"status"` // "active", "frozen", "drained", "pending"
	DailyLimitMicros int64 `json:"daily_limit_micros"`
	SpentTodayMicros int64 `json:"spent_today_micros"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// DailyRemaining returns remaining daily spend in micros.
func (w *WalletStatus) DailyRemaining() int64 {
	if w.DailyLimitMicros == 0 {
		return w.BalanceMicros // no daily limit
	}
	remaining := w.DailyLimitMicros - w.SpentTodayMicros
	if remaining < 0 {
		return 0
	}
	return remaining
}

// PayRequest is the request body for POST /v1/payments/pay.
type PayRequest struct {
	ToWalletID     string `json:"to_wallet_id"`
	AmountUSD      string `json:"amount_usd"`
	IdempotencyKey string `json:"idempotency_key"`
	Description    string `json:"description,omitempty"`
}

// PaymentReceipt is the success response from POST /v1/payments/pay (200).
type PaymentReceipt struct {
	LedgerEntryID  int64  `json:"ledger_entry_id"`
	FromWalletID   string `json:"from_wallet_id"`
	ToWalletID     string `json:"to_wallet_id"`
	AmountUSD      string `json:"amount_usd"`
	AmountMicros   int64  `json:"amount_micros"`
	SpreadMicros   int64  `json:"spread_micros"`
	NetAmountUSD   string `json:"net_amount_usd"`
	NetAmountMicros int64 `json:"net_amount_micros"`
	IdempotencyKey string `json:"idempotency_key"`
	CreatedAt      string `json:"created_at"`
}

// PendingApproval is the 202 response when payment requires owner approval.
type PendingApproval struct {
	Status     string `json:"status"` // "pending_approval"
	ApprovalID string `json:"approval_id"`
	PaymentID  string `json:"payment_id"`
	Message    string `json:"message"`
}

// PayResult wraps the pay endpoint response, which can be either a receipt (200)
// or a pending approval (202).
type PayResult struct {
	Completed       bool
	Receipt         *PaymentReceipt
	PendingApproval *PendingApproval
}

// PermitRequest is the request body for POST /v1/auth/permit.
type PermitRequest struct {
	WalletID  string `json:"wallet_id"`
	Scope     string `json:"scope"` // "pay", "session", "fund"
	Timestamp int64  `json:"timestamp"`
	Signature string `json:"signature"`
}

// PermitResponse is the response from POST /v1/auth/permit.
type PermitResponse struct {
	Permit    string `json:"permit"` // "opp_session_..."
	ExpiresAt string `json:"expires_at"`
	Scope     string `json:"scope"`
}

// HistoryResponse is the response from GET /v1/payments/history.
type HistoryResponse struct {
	Items  []LedgerEntry `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

// LedgerEntry represents a single historical transaction.
type LedgerEntry struct {
	ID              int64  `json:"id"`
	IdempotencyKey  string `json:"idempotency_key"`
	EntryType       string `json:"entry_type"` // "transfer", "deposit", "withdraw", "refund"
	FromWalletID    string `json:"from_wallet_id"`
	ToWalletID      string `json:"to_wallet_id"`
	AmountUSD       string `json:"amount_usd"`
	AmountMicros    int64  `json:"amount_micros"`
	SpreadMicros    int64  `json:"spread_micros"`
	NetAmountUSD    string `json:"net_amount_usd"`
	NetAmountMicros int64  `json:"net_amount_micros"`
	Currency        string `json:"currency"`
	Description     string `json:"description"`
	CreatedAt       string `json:"created_at"`
}

// APIError represents an OrbitalPay API error response.
type APIError struct {
	Detail    string `json:"detail"`
	ErrorCode string `json:"error_code"`
	RequestID string `json:"request_id"`
}

func (e *APIError) Error() string {
	return e.ErrorCode + ": " + e.Detail
}
