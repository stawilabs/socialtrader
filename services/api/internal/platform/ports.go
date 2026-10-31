// Package platform defines integration ports for shared Stawi / Antinvestor systems.
// Implementations may be no-ops in LP-1.0 and swapped for real Connect clients later
// without changing trading business logic.
package platform

import (
	"context"
	"time"
)

// ---------------------------------------------------------------------------
// Identity & profile (reuse profile service)
// ---------------------------------------------------------------------------

// Identity holds authenticated subject claims from the platform auth plane.
type Identity struct {
	SubjectID   string // platform user id
	Wallet      string // primary linked EOA if any
	DisplayName string
	TenantID    string
	PartitionID string
}

// AuthPort validates sessions / SIWE / OIDC and resolves identity.
// Align with github.com/antinvestor/common interceptors + security.ClaimsFromContext.
type AuthPort interface {
	// AuthenticateRequest extracts identity from headers/cookies/JWT.
	// Returns nil identity (not error) when unauthenticated is allowed.
	AuthenticateRequest(ctx context.Context, authorizationHeader string) (*Identity, error)
	// IssueSIWEChallenge returns a nonce for wallet login (optional LP path).
	IssueSIWEChallenge(ctx context.Context, address string) (nonce string, expires time.Time, err error)
	// VerifySIWE verifies a signed SIWE message and returns a session token.
	VerifySIWE(ctx context.Context, address, message, signature string) (sessionToken string, identity *Identity, err error)
}

// ProfilePort loads/updates public trader profiles (handle, avatar, bio).
// Align with antinvestor profile Connect APIs.
type ProfilePort interface {
	GetByWallet(ctx context.Context, wallet string) (*Profile, error)
	GetByHandle(ctx context.Context, handle string) (*Profile, error)
	UpsertLocalCache(ctx context.Context, p *Profile) error
}

// Profile is a platform-agnostic trader profile projection.
type Profile struct {
	ID          string
	Wallet      string
	Handle      string
	DisplayName string
	Bio         string
	AvatarURL   string
	Verified    bool // platform KYC / badge — distinct from on-chain verified PnL
	CreatedAt   time.Time
}

// ---------------------------------------------------------------------------
// Notifications
// ---------------------------------------------------------------------------

// NotificationPort sends user-facing alerts (fills, liquidations later, copy events).
// Align with antinvestor notification Connect APIs.
type NotificationPort interface {
	Notify(ctx context.Context, n Notification) error
}

type Notification struct {
	UserID   string
	Wallet   string
	Channel  string // push, email, in_app
	Template string
	Payload  map[string]string
}

// ---------------------------------------------------------------------------
// Payments / fiat rails (future on-ramps; not custody of trading funds)
// ---------------------------------------------------------------------------

// PaymentPort abstracts deposits of fiat→stable or billing — not CLOB vault.
// Keep separate from AssetVault so trading remains non-custodial crypto.
type PaymentPort interface {
	CreateOnRampSession(ctx context.Context, userID, wallet, asset string, amountUSD string) (sessionID string, redirectURL string, err error)
}

// ---------------------------------------------------------------------------
// Chat / social messaging
// ---------------------------------------------------------------------------

// ChatPort opens channels between users or trader support rooms.
// Align with stawilabs/chat Connect gateway.
type ChatPort interface {
	EnsureTraderChannel(ctx context.Context, traderWallet, followerUserID string) (channelID string, err error)
}

// ---------------------------------------------------------------------------
// No-op defaults for LP-1.0 (trading works without platform mesh)
// ---------------------------------------------------------------------------

type NoopAuth struct{}

func (NoopAuth) AuthenticateRequest(context.Context, string) (*Identity, error) {
	return nil, nil
}
func (NoopAuth) IssueSIWEChallenge(context.Context, string) (string, time.Time, error) {
	return "", time.Time{}, ErrNotConfigured
}
func (NoopAuth) VerifySIWE(context.Context, string, string, string) (string, *Identity, error) {
	return "", nil, ErrNotConfigured
}

type NoopProfile struct{}

func (NoopProfile) GetByWallet(context.Context, string) (*Profile, error) { return nil, ErrNotFound }
func (NoopProfile) GetByHandle(context.Context, string) (*Profile, error) { return nil, ErrNotFound }
func (NoopProfile) UpsertLocalCache(context.Context, *Profile) error      { return nil }

type NoopNotification struct{}

func (NoopNotification) Notify(context.Context, Notification) error { return nil }

type NoopPayment struct{}

func (NoopPayment) CreateOnRampSession(context.Context, string, string, string, string) (string, string, error) {
	return "", "", ErrNotConfigured
}

type NoopChat struct{}

func (NoopChat) EnsureTraderChannel(context.Context, string, string) (string, error) {
	return "", ErrNotConfigured
}

// Sentinel errors for ports
type portError string

func (e portError) Error() string { return string(e) }

const (
	ErrNotConfigured portError = "platform: integration not configured"
	ErrNotFound      portError = "platform: not found"
)

// Bundle groups ports injected into business services.
type Bundle struct {
	Auth     AuthPort
	Profile  ProfilePort
	Notify   NotificationPort
	Payments PaymentPort
	Chat     ChatPort
}

// NewNoopBundle returns LP-1.0 safe defaults.
func NewNoopBundle() Bundle {
	return Bundle{
		Auth:     NoopAuth{},
		Profile:  NoopProfile{},
		Notify:   NoopNotification{},
		Payments: NoopPayment{},
		Chat:     NoopChat{},
	}
}
