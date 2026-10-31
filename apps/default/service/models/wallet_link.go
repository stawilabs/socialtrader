package models

import (
	"time"

	"github.com/pitabwire/frame/v3/data"
)

// WalletLink binds one profile to one wallet. Both sides are unique: a
// wallet belongs to at most one profile and a profile has at most one wallet.
// Wallet is stored in EIP-55 form; WalletLower serves case-insensitive lookups.
type WalletLink struct {
	data.BaseModel
	ProfileID   string `gorm:"type:varchar(50);uniqueIndex:idx_wallet_link_profile"`
	Wallet      string `gorm:"type:varchar(42)"`
	WalletLower string `gorm:"type:varchar(42);uniqueIndex:idx_wallet_link_wallet"`
	LinkedAt    time.Time
	// PreviousProfileID and MovedAt record the profile the wallet was taken
	// from when it moved between profiles; carried forward by a same-profile
	// relink.
	PreviousProfileID string `gorm:"type:varchar(50)"`
	MovedAt           *time.Time
}

// TableName returns the database table name for WalletLink.
func (*WalletLink) TableName() string { return "wallet_links" }

// LinkNonce is a SIWE nonce issued to a profile; Message is the full EIP-4361
// text the wallet signs. It is consumed once, before ExpiresAt.
type LinkNonce struct {
	data.BaseModel
	Nonce     string `gorm:"type:varchar(64);uniqueIndex:idx_link_nonce"`
	ProfileID string `gorm:"type:varchar(50);index"`
	// Wallet is the EIP-55 address the message was issued for.
	Wallet    string `gorm:"type:varchar(42)"`
	Message   string `gorm:"type:text"`
	ExpiresAt time.Time
	Used      bool
}

// TableName returns the database table name for LinkNonce.
func (*LinkNonce) TableName() string { return "link_nonces" }
