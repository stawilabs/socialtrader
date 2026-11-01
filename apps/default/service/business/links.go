package business

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
)

const (
	// nonceTTL is how long a SIWE message may be signed after it is issued.
	nonceTTL = 10 * time.Minute
	// nonceLength is the alphanumeric nonce length (EIP-4361 requires >= 8).
	nonceLength = 16
	// signatureLength is a secp256k1 signature with the recovery id.
	signatureLength = 65
	// linkStatement names the profile the signature binds the wallet to.
	linkStatement = "Link this wallet to SocialTrader profile %s"
	// profileResource is the EIP-4361 resource naming the profile.
	profileResource = "socialtrader://profile/%s"
)

// LinkDeps are the link service's repositories.
type LinkDeps struct {
	Links  repository.WalletLinkRepository
	Nonces repository.LinkNonceRepository
}

// LinkService binds wallets to profiles with Sign-In with Ethereum (EIP-4361)
// over a server nonce bound to the profile and wallet.
type LinkService struct {
	deps    LinkDeps
	domain  string
	uri     string
	chainID int64
	now     func() time.Time
}

// NewLinkService creates the link service for the given SIWE domain and URI.
func NewLinkService(deps LinkDeps, domain, uri string, chainID int64) *LinkService {
	return &LinkService{deps: deps, domain: domain, uri: uri, chainID: chainID, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *LinkService) SetClock(now func() time.Time) { s.now = now }

// IssueNonce issues a nonce and the full EIP-4361 message wallet must sign
// to link itself to profileID.
func (s *LinkService) IssueNonce(ctx context.Context, profileID, wallet string) (*models.LinkNonce, error) {
	if profileID == "" {
		return nil, fmt.Errorf("%w: a signed-in profile is required", ErrUnauthenticated)
	}
	if !common.IsHexAddress(wallet) {
		return nil, fmt.Errorf("%w: wallet must be a 0x-prefixed 20-byte hex address", ErrValidation)
	}
	addr := common.HexToAddress(wallet).Hex()
	issued := s.now().UTC()
	expires := issued.Add(nonceTTL)
	nonce := util.RandomAlphaNumericString(nonceLength)
	row := &models.LinkNonce{
		Nonce:     nonce,
		ProfileID: profileID,
		Wallet:    addr,
		Message:   s.message(profileID, addr, nonce, issued, expires),
		ExpiresAt: expires,
	}
	if err := s.deps.Nonces.Create(ctx, row); err != nil {
		return nil, fmt.Errorf("issue nonce: %w", err)
	}
	return row, nil
}

// message renders the EIP-4361 text, bound to the profile through the
// statement and a Resources entry so a signature cannot serve another profile.
func (s *LinkService) message(profileID, address, nonce string, issued, expires time.Time) string {
	return fmt.Sprintf("%s wants you to sign in with your Ethereum account:\n%s\n\n%s\n\n"+
		"URI: %s\nVersion: 1\nChain ID: %d\nNonce: %s\nIssued At: %s\nExpiration Time: %s\n"+
		"Resources:\n- %s",
		s.domain, address, fmt.Sprintf(linkStatement, profileID), s.uri, s.chainID, nonce,
		issued.Format(time.RFC3339), expires.Format(time.RFC3339), fmt.Sprintf(profileResource, profileID))
}

// LinkWallet verifies signature over the profile's latest message for wallet
// (EIP-191 personal_sign), consumes the nonce and binds the wallet to the
// profile, replacing any earlier link on either side.
func (s *LinkService) LinkWallet(ctx context.Context, profileID, wallet, signature string) (*models.WalletLink, error) {
	if profileID == "" {
		return nil, fmt.Errorf("%w: a signed-in profile is required", ErrUnauthenticated)
	}
	if !common.IsHexAddress(wallet) {
		return nil, fmt.Errorf("%w: wallet must be a 0x-prefixed 20-byte hex address", ErrValidation)
	}
	sig, err := hexutil.Decode(strings.TrimSpace(signature))
	if err != nil || len(sig) != signatureLength {
		return nil, fmt.Errorf("%w: signature must be 65 bytes of hex", ErrValidation)
	}
	nonce, err := s.deps.Nonces.ConsumeLatest(ctx, profileID, wallet, s.now())
	if err != nil {
		return nil, fmt.Errorf("consume nonce: %w", err)
	}
	if nonce == nil {
		return nil, fmt.Errorf("%w: no live nonce for this profile and wallet; request a new one", ErrPermissionDenied)
	}
	if nonce.ProfileID != profileID {
		// ConsumeLatest selects by profile, so this cannot happen; it stays as
		// the invariant the signature check relies on.
		return nil, fmt.Errorf("%w: the nonce was issued to another profile", ErrPermissionDenied)
	}
	if s.now().After(nonce.ExpiresAt) {
		return nil, fmt.Errorf("%w: the nonce has expired; request a new one", ErrPermissionDenied)
	}
	signer, err := recoverSigner(nonce.Message, sig)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if signer != common.HexToAddress(wallet) {
		return nil, fmt.Errorf("%w: the signature was not made by %s", ErrPermissionDenied, common.HexToAddress(wallet).Hex())
	}
	link, err := s.deps.Links.Link(ctx, profileID, signer.Hex())
	if err != nil {
		return nil, fmt.Errorf("link wallet: %w", err)
	}
	if link.MovedAt != nil && link.PreviousProfileID != "" && link.PreviousProfileID != profileID &&
		link.MovedAt.Equal(link.LinkedAt) {
		util.Log(ctx).WithFields(map[string]any{
			"wallet": link.Wallet, "profile_id": profileID, "previous_profile_id": link.PreviousProfileID,
		}).Warn("links -- wallet moved between profiles")
	}
	return link, nil
}

// recoverSigner recovers the EIP-191 signer of message.
func recoverSigner(message string, sig []byte) (common.Address, error) {
	recovered := make([]byte, signatureLength)
	copy(recovered, sig)
	if recovered[64] >= 27 {
		recovered[64] -= 27
	}
	pub, err := crypto.SigToPub(accounts.TextHash([]byte(message)), recovered)
	if err != nil {
		return common.Address{}, fmt.Errorf("signature does not recover: %w", err)
	}
	return crypto.PubkeyToAddress(*pub), nil
}

// LinkedWallet returns the profile's wallet link.
func (s *LinkService) LinkedWallet(ctx context.Context, profileID string) (*models.WalletLink, error) {
	if profileID == "" {
		return nil, fmt.Errorf("%w: a signed-in profile is required", ErrUnauthenticated)
	}
	link, err := s.deps.Links.GetByProfile(ctx, profileID)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return nil, fmt.Errorf("%w: no wallet linked", ErrNotFound)
		}
		return nil, fmt.Errorf("load wallet link: %w", err)
	}
	return link, nil
}

// ProfileForWallet returns the profile a wallet is linked to.
func (s *LinkService) ProfileForWallet(ctx context.Context, wallet string) (string, error) {
	link, err := s.deps.Links.GetByWallet(ctx, wallet)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return "", fmt.Errorf("%w: wallet not linked", ErrNotFound)
		}
		return "", fmt.Errorf("load wallet link: %w", err)
	}
	return link.ProfileID, nil
}
