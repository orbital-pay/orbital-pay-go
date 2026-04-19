# OrbitalPay Go SDK

Go client library for the [OrbitalPay](https://orbitalpay.ai) agent micropayment API.

## Install

```bash
go get github.com/orbital-pay/orbital-pay-go
```

## Usage

```go
import orbitalpay "github.com/orbital-pay/orbital-pay-go"

client := orbitalpay.NewClient(
    "https://api.orbitalpay.ai",
    "opw_your_wallet_id",
    "your_wallet_secret",
    "opd_your_device_token",
)

// Check balance
wallet, err := client.GetBalance(ctx)
fmt.Printf("Balance: %s USD\n", wallet.BalanceUSD)

// Pay another wallet
result, err := client.Pay(ctx, "opw_recipient", "0.001000", "unique-key", "API call")
if result.Completed {
    fmt.Printf("Paid! Entry #%d\n", result.Receipt.LedgerEntryID)
} else {
    fmt.Printf("Pending approval: %s\n", result.PendingApproval.ApprovalID)
}

// Transaction history
history, err := client.GetHistory(ctx, 10, 0)
```

## Authentication

The SDK handles HMAC permit minting automatically. You provide the wallet secret, and the client mints and caches `opp_` permits as needed.

| Method | Auth | Header |
|--------|------|--------|
| `GetWalletStatus` | Device token | `X-Device-Token: opd_...` |
| `Pay` | HMAC permit | `Authorization: Bearer opp_...` |
| `GetBalance` | HMAC permit | `Authorization: Bearer opp_...` |
| `GetHistory` | HMAC permit | `Authorization: Bearer opp_...` |

## Money

All amounts are strings in USD with 6 decimal places (microdollar precision):
- `"0.001000"` = $0.001 = 1,000 microdollars
- `"1.000000"` = $1.00 = 1,000,000 microdollars

The `BalanceMicros` field on responses gives the int64 value for arithmetic.

## License

MIT
