package barebitcoin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"time"
)

const (
	EnvPublicKey = "BAREBITCOIN_PUBLIC_KEY"
	EnvSecretKey = "BAREBITCOIN_SECRET_KEY"

	BaseURL = "https://api.bb.no"
)

type HTTPClient struct {
	apiKey      string
	secretKey   string
	accessToken string
	baseURL     string
	client      *http.Client
}

// NewHTTPClient creates a new HTTP client using environment variables for API keys.
func NewHTTPClient() *HTTPClient {
	apiKey := os.Getenv(EnvPublicKey)
	secretKey := os.Getenv(EnvSecretKey)
	if apiKey == "" || secretKey == "" {
		panic("BAREBITCOIN_PUBLIC_KEY and BAREBITCOIN_SECRET_KEY environment variables must be set")
	}
	return &HTTPClient{
		apiKey:    apiKey,
		secretKey: secretKey,
		baseURL:   BaseURL,
		client:    &http.Client{Timeout: 30 * time.Second},
	}
}

// NewHTTPClientWithKeys creates a new HTTP client with the provided API keys.
func NewHTTPClientWithKeys(apiKey, secretKey string) *HTTPClient {
	return &HTTPClient{
		apiKey:    apiKey,
		secretKey: secretKey,
		baseURL:   BaseURL,
		client:    &http.Client{Timeout: 30 * time.Second},
	}
}

// NewHTTPClientWithAccessToken creates a new HTTP client that authenticates
// with an OAuth2 access token, sent as a bearer token. Only some endpoints
// accept access tokens, depending on the token's scopes; the others respond
// with an APIError. Refreshing the token is up to the caller.
func NewHTTPClientWithAccessToken(accessToken string) *HTTPClient {
	return &HTTPClient{
		accessToken: accessToken,
		baseURL:     BaseURL,
		client:      &http.Client{Timeout: 30 * time.Second},
	}
}

// The prices a user can expect to pay for a given amount of BTCNOK,
// with a given payment method.
type UserPrice struct {
	Buy  float64 `json:"buy"`
	Sell float64 `json:"sell"`
}

type Currency string

const (
	CurrencyUnspecified Currency = "CURRENCY_UNSPECIFIED"
	CurrencyNOK         Currency = "CURRENCY_NOK"
	CurrencyBTC         Currency = "CURRENCY_BTC"
)

type NewLightningInvoiceRequest struct {
	// If empty, the default account is used.
	AccountID string `json:"accountId,omitempty"`

	// The currency the invoice is denominated in. Once created, the invoice is
	// for a specific amount of bitcoin.
	Currency Currency `json:"currency"`

	// The amount of the invoice, in the requested currency. Setting to 0
	// creates an invoice where any amount is accepted.
	Amount float64 `json:"amount"`

	// Public description of the invoice. The invoice commits to it through its
	// description hash; the memo field is left empty, so most wallets do not
	// show it to the payer.
	PublicDescription string `json:"publicDescription,omitempty"`

	// Free-form text description of the invoice. Can be used to correlate with your own systems.
	// Only shown to the creator of this invoice, within the Bare Bitcoin systems.
	InternalDescription string `json:"internalDescription,omitempty"`

	// How long the invoice stays payable, counted from when it is created.
	// At least 60 seconds, at most 24 hours. If 0, the invoice expires after
	// 24 hours.
	ExpirySeconds uint32 `json:"expirySeconds,omitempty"`
}

type NewLightningInvoiceResponse struct {
	DepositDestinationID string `json:"depositDestinationId"`
	Invoice              string `json:"invoice"`

	// When the invoice stops being payable. This is the expiry encoded into
	// the invoice itself, so a payer's wallet enforces it too.
	ExpiresAt time.Time `json:"expiresAt"`
}

type LightningInvoiceStatus string

const (
	LightningInvoiceStatusUnspecified LightningInvoiceStatus = "INVOICE_STATUS_UNSPECIFIED"
	LightningInvoiceStatusUnpaid      LightningInvoiceStatus = "INVOICE_STATUS_UNPAID"
	LightningInvoiceStatusPending     LightningInvoiceStatus = "INVOICE_STATUS_PENDING"
	LightningInvoiceStatusPaid        LightningInvoiceStatus = "INVOICE_STATUS_PAID"
	LightningInvoiceStatusExpired     LightningInvoiceStatus = "INVOICE_STATUS_EXPIRED"
	LightningInvoiceStatusCanceled    LightningInvoiceStatus = "INVOICE_STATUS_CANCELED"
)

type GetLightningInvoiceResponse struct {
	DepositDestinationID string                 `json:"depositDestinationId"`
	Invoice              string                 `json:"invoice"`
	Status               LightningInvoiceStatus `json:"status"`

	// When the invoice stops being payable. This is the expiry encoded into
	// the invoice itself, so a payer's wallet enforces it too.
	ExpiresAt time.Time `json:"expiresAt"`

	// The amount the payer sent, in millisatoshis. Set only when the invoice
	// is paid. Never less than the invoice amount, but can be more, since
	// Lightning nodes accept overpayment.
	AmountReceivedMillisatoshi string `json:"amountReceivedMillisatoshi"`

	// When the invoice was paid. Nil unless the invoice is paid.
	PaidAt *time.Time `json:"paidAt,omitempty"`

	// The payment preimage, hex encoded. Its SHA-256 hash is the payment hash
	// of the invoice, so it is proof of payment. Set only when the invoice is
	// paid.
	Preimage string `json:"preimage"`
}

type WithdrawalStatus string

const (
	WithdrawalStatusUnspecified WithdrawalStatus = "WITHDRAWAL_STATUS_UNSPECIFIED"
	WithdrawalStatusPending     WithdrawalStatus = "WITHDRAWAL_STATUS_PENDING"
	WithdrawalStatusCompleted   WithdrawalStatus = "WITHDRAWAL_STATUS_COMPLETED"
	WithdrawalStatusFailed      WithdrawalStatus = "WITHDRAWAL_STATUS_FAILED"
)

type GetBitcoinWithdrawalResponse struct {
	WithdrawalID string           `json:"withdrawalId"`
	Destination  string           `json:"destination"`
	Network      Network          `json:"network"`
	AmountBTC    float64          `json:"amountBtc"`
	AmountNOK    float64          `json:"amountNok"`
	Status       WithdrawalStatus `json:"status"`
	CreatedAt    time.Time        `json:"createdAt"`
	SentAt       time.Time        `json:"sentAt"`
}

type PriceResponse struct {
	// The mid price.
	Price float64 `json:"price"`

	// Current bid price, without fees.
	Bid float64 `json:"bid"`

	// Current ask price, without fees.
	Ask float64 `json:"ask"`

	// The time the price was fetched.
	Timestamp time.Time `json:"timestamp"`

	// Effective price, when paying with card.
	Card UserPrice `json:"card"`

	// Effective price, when paying with bank transfer.
	Bank UserPrice `json:"bank"`
}

// FetchBitcoinNOKPrice fetches the current BTCNOK price with the standard
// fees. It does not require API keys.
func FetchBitcoinNOKPrice(ctx context.Context) (*PriceResponse, error) {
	client := NewHTTPClientWithKeys("", "")
	return client.GetPrice(ctx, 0)
}

type Network string

const (
	NetworkUnspecified Network = "NETWORK_UNSPECIFIED"
	NetworkBitcoin     Network = "NETWORK_BITCOIN"
	NetworkLightning   Network = "NETWORK_LIGHTNING"
)

type DepositDestination struct {
	Destination string  `json:"destination"`
	Network     Network `json:"network"`
}

type DepositDestinationsResponse struct {
	OnchainAddress   *DepositDestination `json:"onchainAddress,omitempty"`
	LightningAddress *DepositDestination `json:"lightningAddress,omitempty"`
	LNURLPay         *DepositDestination `json:"lnurlPay,omitempty"`
}

func (c *HTTPClient) ListBitcoinDepositDestinations(ctx context.Context, accountID string) (*DepositDestinationsResponse, error) {
	var response DepositDestinationsResponse
	path := "/v1/deposit-destinations/bitcoin"
	if accountID != "" {
		path += "?accountId=" + accountID
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

func (c *HTTPClient) CreateLightningInvoice(ctx context.Context, req *NewLightningInvoiceRequest) (*NewLightningInvoiceResponse, error) {
	var response NewLightningInvoiceResponse
	err := c.doPostRequest(ctx, "/v1/deposit-destinations/bitcoin/invoice", req, &response)
	return &response, err
}

func (c *HTTPClient) GetLightningInvoice(ctx context.Context, id string) (*GetLightningInvoiceResponse, error) {
	var response GetLightningInvoiceResponse
	err := c.doGetRequest(ctx, "/v1/deposit-destinations/bitcoin/invoice/"+id, &response)
	return &response, err
}

type Order struct {
	OrderID   string         `json:"orderId"`
	Type      OrderType      `json:"type"`
	Direction OrderDirection `json:"direction"`
	Amount    float64        `json:"amount"`
	CreatedAt time.Time      `json:"createdAt"`
}

type OpenOrdersResponse struct {
	Orders []Order `json:"orders"`
}

func (c *HTTPClient) GetOrders(ctx context.Context) (*OpenOrdersResponse, error) {
	var response OpenOrdersResponse
	err := c.doGetRequest(ctx, "/v1/orders", &response)
	return &response, err
}

type OrderType string

const (
	OrderTypeUnspecified OrderType = "ORDER_TYPE_UNSPECIFIED"
	OrderTypeMarket      OrderType = "ORDER_TYPE_MARKET"
	OrderTypeLimit       OrderType = "ORDER_TYPE_LIMIT"
)

type OrderDirection string

const (
	OrderDirectionUnspecified OrderDirection = "DIRECTION_UNSPECIFIED"
	OrderDirectionBuy         OrderDirection = "DIRECTION_BUY"
	OrderDirectionSell        OrderDirection = "DIRECTION_SELL"
)

type NewOrderRequest struct {
	// The bitcoin account to use for this order. Empty for default account.
	AccountID string `json:"accountId,omitempty"`

	Type      OrderType      `json:"type"`
	Direction OrderDirection `json:"direction"`

	// Amount to spend. Must be positive. When buying, this is the amount
	// in NOK. When selling, this is the amount in BTC.
	Amount float64 `json:"amount"`

	// Free-form text description of the order. Can be used to correlate with
	// your own systems.
	Description string `json:"description,omitempty"`

	// The price to buy or sell at. Only used for limit orders.
	Price float64 `json:"price,omitempty"`
}

type NewOrderResponse struct {
	// ID of the created order.
	OrderID string `json:"orderId"`

	// If this was a market order, the order resulted in a trade.
	// Empty if not market order.
	TradeID string `json:"tradeId"`
}

func (c *HTTPClient) CreateOrder(ctx context.Context, req *NewOrderRequest) (*NewOrderResponse, error) {
	var response NewOrderResponse
	err := c.doPostRequest(ctx, "/v1/orders", req, &response)
	return &response, err
}

func (c *HTTPClient) DeleteOrder(ctx context.Context, orderID string) error {
	return c.doDeleteRequest(ctx, "/v1/orders/"+orderID, nil)
}

type Trade struct {
	ID string `json:"id"`

	// The bitcoin account the trade belongs to.
	AccountID string `json:"accountId"`

	Direction OrderDirection `json:"direction"`

	// Stringified decimal number: the NOK amount paid when buying, or
	// received when selling.
	AmountNOK string `json:"amountNok"`

	// Stringified decimal number with 8 decimal places: the BTC amount
	// received when buying, or sold when selling.
	AmountBTC string `json:"amountBtc"`

	// Stringified decimal number. When the fee is zero, FeeCurrency may be
	// empty.
	FeeAmount   string `json:"feeAmount"`
	FeeCurrency string `json:"feeCurrency"`

	CreateTime time.Time `json:"createTime"`
}

type ListTradesRequest struct {
	// Items per page (max 200). When 0, all matching trades are returned.
	PageSize int32

	// Trades are listed newest first, so pagination walks backward in time.
	// Only return trades created before this time. Pass NextBefore from the
	// previous response (together with NextBeforeID) to fetch the next page.
	Before time.Time

	// Pagination cursor tiebreaker. Pass NextBeforeID from the previous
	// response. Only meaningful together with Before.
	BeforeID string
}

type ListTradesResponse struct {
	Trades []Trade `json:"trades"`

	// True if there are more trades to fetch.
	HasMore bool `json:"hasMore"`

	// Cursor for the next page: pass this as Before in the next request.
	NextBefore time.Time `json:"nextBefore"`

	// Tiebreaker for the cursor: pass this as BeforeID in the next request.
	NextBeforeID string `json:"nextBeforeId"`
}

// ListTrades lists the user's executed trades, newest first. If req is nil,
// all trades are returned.
func (c *HTTPClient) ListTrades(ctx context.Context, req *ListTradesRequest) (*ListTradesResponse, error) {
	var response ListTradesResponse
	path := "/v1/trades"
	if req != nil {
		q := url.Values{}
		if req.PageSize > 0 {
			q.Set("pageSize", strconv.FormatInt(int64(req.PageSize), 10))
		}
		if !req.Before.IsZero() {
			q.Set("before", req.Before.Format(time.RFC3339Nano))
		}
		if req.BeforeID != "" {
			q.Set("beforeId", req.BeforeID)
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

// Public service

func (c *HTTPClient) GetPrice(ctx context.Context, amount float64) (*PriceResponse, error) {
	var response PriceResponse
	path := "/v1/price/nok"
	// Does not require authentication
	if amount > 0 {
		path += "?amount=" + strconv.FormatFloat(amount, 'f', -1, 64)
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

type VolumeStats struct {
	AmountNOK      float64 `json:"amountNok"`
	AmountBTC      float64 `json:"amountBtc"`
	BuyPercentage  float64 `json:"buyPercentage"`
	NumberOfTrades int32   `json:"numberOfTrades"`
}

type VolumeResponse struct {
	Daily   VolumeStats `json:"daily"`
	Monthly VolumeStats `json:"monthly"`
	Yearly  VolumeStats `json:"yearly"`
	Last24h VolumeStats `json:"last24h"`

	// Rolling windows, regardless of the requested date.
	Last7d   VolumeStats `json:"last7d"`
	Last30d  VolumeStats `json:"last30d"`
	Last365d VolumeStats `json:"last365d"`
	AllTime  VolumeStats `json:"allTime"`
}

func (c *HTTPClient) GetVolume(ctx context.Context, date string) (*VolumeResponse, error) {
	var response VolumeResponse
	path := "/v1/volume"
	if date != "" {
		path += "?date=" + date
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

type DailyTradeVolumesResponse struct {
	// Today's volume is the amount traded so far.
	Days []DailyTradeVolume `json:"days"`
}

type DailyTradeVolume struct {
	// YYYY-MM-DD, Oslo calendar day.
	Date      string  `json:"date"`
	AmountNOK float64 `json:"amountNok"`
}

// GetDailyTradeVolumes fetches Bare Bitcoin customer trade volume for each
// Oslo calendar day, oldest first. startDate is the first day to include
// (YYYY-MM-DD), and days is the number of consecutive days to return. Empty
// or zero values use the API defaults.
func (c *HTTPClient) GetDailyTradeVolumes(ctx context.Context, startDate string, days int32) (*DailyTradeVolumesResponse, error) {
	var response DailyTradeVolumesResponse
	path := "/v1/volume/daily"
	q := url.Values{}
	if startDate != "" {
		q.Set("startDate", startDate)
	}
	if days > 0 {
		q.Set("days", strconv.FormatInt(int64(days), 10))
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	// Does not require authentication
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

type VolumeHistoricResponse struct {
	DailyVolume        []VolumeHistoricDailyVolume `json:"dailyVolume"`
	ShareOfTotalVolume map[string]float64          `json:"shareOfTotalVolume"`
}

type VolumeHistoricDailyVolume struct {
	Date  string                               `json:"date"`
	Stats map[string]VolumeHistoricMarketStats `json:"stats"`
}

type VolumeHistoricMarketStats struct {
	Name               string  `json:"name"`
	Color              string  `json:"color"`
	VolumeNOK          float64 `json:"volumeNok"`
	VolumeBTC          float64 `json:"volumeBtc"`
	ShareOfTotalVolume float64 `json:"shareOfTotalVolume"`
}

// GetVolumeHistoric fetches daily volume per market for a period starting at
// date (YYYY-MM-DD) and running until today. If date is empty, the period
// starts one month ago.
func (c *HTTPClient) GetVolumeHistoric(ctx context.Context, date string) (*VolumeHistoricResponse, error) {
	var response VolumeHistoricResponse
	path := "/v1/volume/historic"
	if date != "" {
		path += "?date=" + date
	}
	// Does not require authentication
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

// Tax service

type TaxAccountBalance struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	// Stringified decimal number with 8 decimal places: the BTC balance of the account.
	BalanceBTC string `json:"balanceBtc"`

	// When this account was deleted. Nil if the account is not deleted.
	// Only ever set when the request asked for deleted accounts.
	DeleteTime *time.Time `json:"deleteTime,omitempty"`
}

type GetTaxBalanceResponse struct {
	// Stringified decimal number: the user's NOK balance.
	BalanceNOK      string              `json:"balanceNok"`
	BitcoinAccounts []TaxAccountBalance `json:"bitcoinAccounts"`
}

// GetTaxBalance fetches the user's current balances: the NOK balance, and the
// balance of each bitcoin account.
func (c *HTTPClient) GetTaxBalance(ctx context.Context, includeDeleted bool) (*GetTaxBalanceResponse, error) {
	var response GetTaxBalanceResponse
	path := "/v1/tax/balance"
	if includeDeleted {
		path += "?includeDeleted=true"
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

type TaxTransactionType string

const (
	TaxTransactionTypeBTCBuy         TaxTransactionType = "TAX_TRANSACTION_TYPE_BTC_BUY"
	TaxTransactionTypeBTCSell        TaxTransactionType = "TAX_TRANSACTION_TYPE_BTC_SELL"
	TaxTransactionTypeBTCWithdrawal  TaxTransactionType = "TAX_TRANSACTION_TYPE_BTC_WITHDRAWAL"
	TaxTransactionTypeBTCDeposit     TaxTransactionType = "TAX_TRANSACTION_TYPE_BTC_DEPOSIT"
	TaxTransactionTypeBTCBonus       TaxTransactionType = "TAX_TRANSACTION_TYPE_BTC_BONUS"
	TaxTransactionTypeFiatDeposit    TaxTransactionType = "TAX_TRANSACTION_TYPE_FIAT_DEPOSIT"
	TaxTransactionTypeFiatWithdrawal TaxTransactionType = "TAX_TRANSACTION_TYPE_FIAT_WITHDRAWAL"
	TaxTransactionTypeBTCAdjustment  TaxTransactionType = "TAX_TRANSACTION_TYPE_BTC_ADJUSTMENT"
	TaxTransactionTypeFiatAdjustment TaxTransactionType = "TAX_TRANSACTION_TYPE_FIAT_ADJUSTMENT"
	TaxTransactionTypeCost           TaxTransactionType = "TAX_TRANSACTION_TYPE_COST"
)

type TaxTransaction struct {
	ID                string             `json:"id"`
	AccountID         string             `json:"accountId"`
	Type              TaxTransactionType `json:"type"`
	SubType           string             `json:"subType"`
	CreateTime        time.Time          `json:"createTime"`
	FinalizeTime      *time.Time         `json:"finalizeTime,omitempty"` // Nil while the transaction is pending
	InAmount          string             `json:"inAmount"`
	InCurrency        string             `json:"inCurrency"`
	OutAmount         string             `json:"outAmount"`
	OutCurrency       string             `json:"outCurrency"`
	FeeAmount         string             `json:"feeAmount"`
	FeeCurrency       string             `json:"feeCurrency"`
	RateMarket        string             `json:"rateMarket"`
	IsPayment         bool               `json:"isPayment"`
	PaymentInfo       string             `json:"paymentInfo"`
	Note              string             `json:"note"`
	USDNOK            string             `json:"usdnok"`
	RunningBalanceBTC string             `json:"runningBalanceBtc"`
}

type ListTaxTransactionsRequest struct {
	// Items per page (max 200). When 0, all matching transactions are returned.
	PageSize int32

	// Transactions are listed oldest first, so pagination walks forward in
	// time. Only return transactions created after this time. Pass NextAfter
	// from the previous response (together with NextAfterID) to fetch the
	// next page.
	After time.Time

	// Pagination cursor tiebreaker. Pass NextAfterID from the previous
	// response. Only meaningful together with After.
	AfterID string

	// Only return transactions created strictly before this time.
	Before time.Time
}

type ListTaxTransactionsResponse struct {
	Transactions []TaxTransaction `json:"transactions"`

	// True if there are more transactions available after the last one returned.
	HasMore bool `json:"hasMore"`

	// Cursor for the next page: pass this as After in the next request.
	NextAfter time.Time `json:"nextAfter"`

	// Tiebreaker for the cursor: pass this as AfterID in the next request.
	NextAfterID string `json:"nextAfterId"`
}

// GetTaxTransactions lists transactions relevant for tax calculation. If req
// is nil, all transactions are returned.
func (c *HTTPClient) GetTaxTransactions(ctx context.Context, req *ListTaxTransactionsRequest) (*ListTaxTransactionsResponse, error) {
	var response ListTaxTransactionsResponse
	path := "/v1/tax/transactions"
	if req != nil {
		q := url.Values{}
		if req.PageSize > 0 {
			q.Set("pageSize", strconv.FormatInt(int64(req.PageSize), 10))
		}
		if !req.After.IsZero() {
			q.Set("after", req.After.Format(time.RFC3339Nano))
		}
		if req.AfterID != "" {
			q.Set("afterId", req.AfterID)
		}
		if !req.Before.IsZero() {
			q.Set("before", req.Before.Format(time.RFC3339Nano))
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

// User service

type ListBitcoinAccountsResponse struct {
	Accounts []BitcoinAccount `json:"accounts"`
	TotalBTC float64          `json:"totalBtc"`
	TotalNOK float64          `json:"totalNok"`
}

type BitcoinAccount struct {
	ID           string     `json:"id"`
	AvailableBTC float64    `json:"availableBtc"`
	TotalBTC     float64    `json:"totalBtc"`
	TotalNOK     float64    `json:"totalNok"`
	Name         string     `json:"name"`
	CreateTime   time.Time  `json:"createTime"`
	DeleteTime   *time.Time `json:"deleteTime,omitempty"`
}

func (c *HTTPClient) GetBitcoinAccounts(ctx context.Context, includeDeleted bool) (*ListBitcoinAccountsResponse, error) {
	var response ListBitcoinAccountsResponse
	path := "/v1/user/bitcoin-accounts"
	if includeDeleted {
		path += "?includeDeleted=true"
	}
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

type GetFiatAccountResponse struct {
	AvailableNOK float64 `json:"availableNok"`
}

func (c *HTTPClient) GetFiatAccount(ctx context.Context) (*GetFiatAccountResponse, error) {
	var response GetFiatAccountResponse
	err := c.doGetRequest(ctx, "/v1/user/fiat-account", &response)
	return &response, err
}

// RevokeConsent revokes the consent given to the OAuth2 application with
// clientID, and invalidates its tokens. An application can only revoke its own
// consent, so the client must be created with NewHTTPClientWithAccessToken
// using one of that application's access tokens.
func (c *HTTPClient) RevokeConsent(ctx context.Context, clientID string) error {
	if c.accessToken == "" {
		return errors.New("revoking consent requires an OAuth2 access token")
	}
	return c.doDeleteRequest(ctx, "/v1/user/applications/consent/"+clientID, nil)
}

// TFRInfo contains travel rule information for a bitcoin withdrawal.
type TFRInfo struct {
	// Full name of the person, or registered name of the organisation, on the
	// other side of the transfer. Always required.
	FullName string `json:"fullName"`

	// Country of the recipient, as an ISO-3166-1 alpha-2 code.
	Country string `json:"country"`

	// Postal address of the recipient. Always required.
	Address string `json:"address"`

	// National identity number of the person, or Norwegian
	// organisasjonsnummer of the organisation. Supply it for self-custody
	// withdrawals. It can be omitted for withdrawals to an exchange.
	NIN string `json:"nin"`

	// Name of the exchange holding the account, as returned by
	// ListSupportedWithdrawalExchanges. Leave empty for self-custody.
	Exchange string `json:"exchange"`

	// True when the destination is a wallet held outside an exchange.
	SelfCustody bool `json:"selfCustody"`

	// True when the wallet or exchange account belongs to the Bare Bitcoin
	// customer. False when it belongs to another person or organisation.
	OwnWallet bool `json:"ownWallet"`
}

type SupportedWithdrawalExchange struct {
	// Pass this name as TFRInfo.Exchange.
	Name string `json:"name"`
}

type ListSupportedWithdrawalExchangesResponse struct {
	Exchanges []SupportedWithdrawalExchange `json:"exchanges"`
}

// ListSupportedWithdrawalExchanges lists the exchanges accepted in
// TFRInfo.Exchange.
func (c *HTTPClient) ListSupportedWithdrawalExchanges(ctx context.Context) (*ListSupportedWithdrawalExchangesResponse, error) {
	var response ListSupportedWithdrawalExchangesResponse
	err := c.doGetRequest(ctx, "/v1/withdrawal-exchanges/bitcoin", &response)
	return &response, err
}

type GetBitcoinWithdrawalRequirementsResponse struct {
	// Whether SendBitcoin needs TFRInfo for this destination. Requirements
	// can change, so SendBitcoin validates the request again when it is
	// submitted.
	TFRInfoRequired bool `json:"tfrInfoRequired"`
}

// GetBitcoinWithdrawalRequirements checks whether a withdrawal to destination
// needs recipient information. destination accepts the same formats as
// SendBitcoinRequest.Destination.
func (c *HTTPClient) GetBitcoinWithdrawalRequirements(ctx context.Context, destination string) (*GetBitcoinWithdrawalRequirementsResponse, error) {
	var response GetBitcoinWithdrawalRequirementsResponse
	path := "/v1/withdrawal-requirements/bitcoin?destination=" + url.QueryEscape(destination)
	err := c.doGetRequest(ctx, path, &response)
	return &response, err
}

type SendBitcoinRequest struct {
	// The ID of the account to send from. If empty, the default account is used.
	AccountID string `json:"accountId"`

	// The bitcoin destination to send funds to.
	//
	// Supported formats:
	// - Bitcoin address (bech32, legacy-segwit, legacy)
	// - Lightning invoice (bolt11)
	// - Lightning address
	// - Lightning LNURL
	Destination string `json:"destination"`

	// The amount to send.
	// This field is required for all destinations except Lightning invoices.
	// If the destination is a Lightning invoice, the amount is derived from the
	// invoice.
	AmountBTC float64 `json:"amountBtc"`

	// Free-form text description of the withdrawal. Can be used to correlate
	// with your own systems.
	Description string `json:"description,omitempty"`

	// Marks the transaction as a payment. This has consequences for how the
	// transaction is exported for tax purposes. It has no effect on the
	// bitcoin transaction itself.
	IsPayment bool `json:"isPayment,omitempty"`

	// Travel rule information. May be required for certain destinations.
	TFRInfo *TFRInfo `json:"tfrInfo,omitempty"`

	// Optional, case-insensitive identifier of up to 128 characters for this
	// withdrawal attempt, unique per user. Use an opaque value such as a
	// random UUID. Reusing a key returns HTTP 409 (AlreadyExists), with the
	// existing withdrawal ID in the error message, even if the inputs differ.
	// Keys do not expire. If empty, there is no duplicate protection.
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

type SendBitcoinResponse struct {
	WithdrawalID string  `json:"withdrawalId"`
	Network      Network `json:"network"`

	// The status of the withdrawal. The withdrawal might immediately succeed,
	// if sending to another user of the Bare Bitcoin platform.
	Status WithdrawalStatus `json:"status"`
}

func (c *HTTPClient) SendBitcoin(ctx context.Context, req *SendBitcoinRequest) (*SendBitcoinResponse, error) {
	var response SendBitcoinResponse
	err := c.doPostRequest(ctx, "/v1/withdrawals/bitcoin", req, &response)
	return &response, err
}

// NOTE: As of 2026-09-29, the API responds with HTTP 500 rather than a 4xx
// status when the withdrawal ID does not exist.
func (c *HTTPClient) GetBitcoinWithdrawal(ctx context.Context, withdrawalID string) (*GetBitcoinWithdrawalResponse, error) {
	var response GetBitcoinWithdrawalResponse
	err := c.doGetRequest(ctx, "/v1/withdrawals/bitcoin/"+withdrawalID, &response)
	return &response, err
}

const (
	headerAPIKey = "x-bb-api-key"
	headerNonce  = "x-bb-api-nonce"
	headerHMAC   = "x-bb-api-hmac"
)

func (c *HTTPClient) doGetRequest(ctx context.Context, path string, out any) error {
	return c.doRequest(ctx, http.MethodGet, path, nil, out)
}

func (c *HTTPClient) doPostRequest(ctx context.Context, path string, body, out any) error {
	return c.doRequest(ctx, http.MethodPost, path, body, out)
}

func (c *HTTPClient) doDeleteRequest(ctx context.Context, path string, out any) error {
	return c.doRequest(ctx, http.MethodDelete, path, nil, out)
}

// HMAC-SHA256 of (URI path + SHA256(nonce + request body)) and base64 decoded secret API key
func (c *HTTPClient) generateHMAC(method, path string, nonce uint64, body []byte) (string, error) {
	encodedData := fmt.Sprintf("%d%s", nonce, string(body))
	summed := sha256.Sum256([]byte(encodedData))
	message := slices.Concat([]byte(method), []byte(path), summed[:])

	decodedSecret, err := base64.StdEncoding.DecodeString(c.secretKey)
	if err != nil {
		return "", fmt.Errorf("invalid HMAC secret: %w", err)
	}

	mac := hmac.New(sha256.New, decodedSecret)
	mac.Write(message)
	macsum := mac.Sum(nil)

	digest := base64.StdEncoding.EncodeToString(macsum)
	return digest, nil
}

// APIError is returned when the API responds with a non-successful status code.
type APIError struct {
	StatusCode int

	// The gRPC status code and message from the response body, if present.
	Code    int
	Message string

	// The raw response body.
	Body []byte
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, string(e.Body))
}

func (c *HTTPClient) doRequest(ctx context.Context, method, path string, body, out any) error {
	url := c.baseURL + path

	var bodyReader io.Reader
	bodyString := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshaling body: %w", err)
		}
		bodyReader = bytes.NewReader(b)
		bodyString = string(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}

	// Add authentication headers if credentials are available. Bearer tokens
	// must not be combined with API key headers, and are never signed.
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	} else if c.apiKey != "" && c.secretKey != "" {
		nonce := uint64(time.Now().UnixNano()) / 1000000
		// Only the URI path is signed, not the query string
		signature, err := c.generateHMAC(method, req.URL.EscapedPath(), nonce, []byte(bodyString))
		if err != nil {
			return fmt.Errorf("generating HMAC: %w", err)
		}

		req.Header.Set(headerAPIKey, c.apiKey)
		req.Header.Set(headerNonce, strconv.FormatUint(nonce, 10))
		req.Header.Set(headerHMAC, signature)
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("making request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	if resp.StatusCode >= 400 {
		apiErr := &APIError{StatusCode: resp.StatusCode, Body: respBody}
		var status struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		// Not every error response is a gRPC status (e.g. HTML from a proxy), so
		// ignore decode errors and leave Code and Message empty in that case.
		if json.Unmarshal(respBody, &status) == nil {
			apiErr.Code = status.Code
			apiErr.Message = status.Message
		}
		return apiErr
	}

	if out != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("unmarshaling response: %w", err)
		}
	}

	return nil
}
