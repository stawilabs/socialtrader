package models

// Market is the domain model for a listed spot market (multi-market ready).
// IDs match on-chain MarketRegistry / MarketFactory.
type Market struct {
	// Symbol is human-readable, e.g. "S/USDC"
	Symbol string `json:"symbol"`
	// ID is the client path key, e.g. "S_USDC"
	ID string `json:"id"`
	// MarketID is the on-chain bytes32 hex (0x…)
	MarketID string `json:"market_id"`
	// Base/Quote are token addresses
	Base      string `json:"base"`
	Quote     string `json:"quote"`
	OrderBook string `json:"order_book"`
	// Metadata for UI / risk
	BaseSymbol    string `json:"base_symbol,omitempty"`
	QuoteSymbol   string `json:"quote_symbol,omitempty"`
	BaseDecimals  uint8  `json:"base_decimals"`
	QuoteDecimals uint8  `json:"quote_decimals"`
	LotSize       string `json:"lot_size,omitempty"`
	MinNotional   string `json:"min_notional,omitempty"`
	TakerFeeBps   uint16 `json:"taker_fee_bps,omitempty"`
	MakerFeeBps   uint16 `json:"maker_fee_bps,omitempty"`
	Active        bool   `json:"active"`
	// Status for conversion UX
	VerifiedListing bool   `json:"verified_listing"`
	RiskLabel       string `json:"risk_label,omitempty"` // e.g. "spot", "experimental"
}
