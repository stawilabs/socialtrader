package models

import "github.com/pitabwire/frame/v3/data"

// Market is a listed spot market. Its ID is the client path key (S_USDC);
// MarketID is the on-chain bytes32 the MarketRegistry knows it by.
type Market struct {
	data.BaseModel
	Symbol        string `gorm:"type:varchar(32)"`
	MarketID      string `gorm:"type:varchar(66);index"`
	Base          string `gorm:"type:varchar(42)"`
	Quote         string `gorm:"type:varchar(42)"`
	OrderBook     string `gorm:"type:varchar(42);index"`
	BaseSymbol    string `gorm:"type:varchar(16)"`
	QuoteSymbol   string `gorm:"type:varchar(16)"`
	BaseDecimals  uint8
	QuoteDecimals uint8
	LotSize       string `gorm:"type:varchar(80)"`
	MinNotional   string `gorm:"type:varchar(80)"`
	TakerFeeBps   uint16
	Active        bool `gorm:"index"`
}

// TableName returns the database table name for Market.
func (*Market) TableName() string { return "markets" }
