package business_test

import (
	"context"
	"crypto/ecdsa"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

type LinkServiceTestSuite struct {
	tests.BaseTestSuite
}

func TestLinkServiceTestSuite(t *testing.T) {
	suite.Run(t, new(LinkServiceTestSuite))
}

type linkFixture struct {
	ctx context.Context
	svc *business.LinkService
	now time.Time
}

func (s *LinkServiceTestSuite) fixture(t *testing.T, dep *definition.DependencyOption) *linkFixture {
	ctx, svc := s.CreateService(t, dep)
	workMan, dbPool := s.GetRepoDeps(ctx, svc)
	f := &linkFixture{ctx: ctx, now: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)}
	f.svc = business.NewLinkService(business.LinkDeps{
		Links:  repository.NewWalletLinkRepository(ctx, dbPool, workMan),
		Nonces: repository.NewLinkNonceRepository(ctx, dbPool, workMan),
	}, "socialtrader.stawi.org", "https://socialtrader.stawi.org", 14601)
	f.svc.SetClock(func() time.Time { return f.now })
	return f
}

func newKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	return key, crypto.PubkeyToAddress(key.PublicKey).Hex()
}

// signSIWE signs message the way a wallet's personal_sign does (EIP-191, v in {27,28}).
func signSIWE(t *testing.T, key *ecdsa.PrivateKey, message string) string {
	t.Helper()
	sig, err := crypto.Sign(accounts.TextHash([]byte(message)), key)
	require.NoError(t, err)
	sig[64] += 27
	return hexutil.Encode(sig)
}

func (s *LinkServiceTestSuite) TestLink_HappyPath() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		key, wallet := newKey(t)
		profile := util.IDString()

		issued, err := f.svc.IssueNonce(f.ctx, profile, wallet)
		require.NoError(t, err)
		require.Len(t, issued.Nonce, 16)
		require.Equal(t, f.now.Add(10*time.Minute), issued.ExpiresAt.UTC())
		msg := issued.Message
		require.True(t, strings.HasPrefix(msg, "socialtrader.stawi.org wants you to sign in with your Ethereum account:\n"+wallet+"\n"), msg)
		for _, line := range []string{"URI: https://socialtrader.stawi.org", "Version: 1", "Chain ID: 14601",
			"Nonce: " + issued.Nonce, "Issued At: 2026-11-01T12:00:00Z", "Expiration Time: 2026-11-01T12:10:00Z"} {
			require.Contains(t, msg, line)
		}

		link, err := f.svc.LinkWallet(f.ctx, profile, wallet, signSIWE(t, key, msg))
		require.NoError(t, err)
		require.Equal(t, profile, link.ProfileID)
		require.Equal(t, wallet, link.Wallet, "stored in EIP-55 form")

		got, err := f.svc.LinkedWallet(f.ctx, profile)
		require.NoError(t, err)
		require.Equal(t, wallet, got.Wallet)

		// Lower-case wallet in the request is accepted; the signature decides.
		issued2, err := f.svc.IssueNonce(f.ctx, profile, strings.ToLower(wallet))
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profile, strings.ToLower(wallet), signSIWE(t, key, issued2.Message))
		require.NoError(t, err)
	})
}

func (s *LinkServiceTestSuite) TestLink_RejectsWrongSigner() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		_, wallet := newKey(t)
		otherKey, _ := newKey(t)
		profile := util.IDString()

		issued, err := f.svc.IssueNonce(f.ctx, profile, wallet)
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, signSIWE(t, otherKey, issued.Message))
		require.ErrorIs(t, err, business.ErrPermissionDenied, "a signature from another key does not link the wallet")

		_, err = f.svc.LinkedWallet(f.ctx, profile)
		require.ErrorIs(t, err, business.ErrNotFound)

		// Garbage signatures are validation failures.
		issued, err = f.svc.IssueNonce(f.ctx, profile, wallet)
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, "0x1234")
		require.ErrorIs(t, err, business.ErrValidation)
		_ = issued
	})
}

func (s *LinkServiceTestSuite) TestLink_RejectsReplayedNonce() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		key, wallet := newKey(t)
		profile := util.IDString()

		issued, err := f.svc.IssueNonce(f.ctx, profile, wallet)
		require.NoError(t, err)
		sig := signSIWE(t, key, issued.Message)
		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, sig)
		require.NoError(t, err)

		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, sig)
		require.ErrorIs(t, err, business.ErrPermissionDenied, "a consumed nonce cannot be replayed")

		// A nonce issued to another profile is foreign to this one.
		foreign, err := f.svc.IssueNonce(f.ctx, util.IDString(), wallet)
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, signSIWE(t, key, foreign.Message))
		require.ErrorIs(t, err, business.ErrPermissionDenied)

		// A nonce issued for another wallet does not serve this one.
		_, otherWallet := newKey(t)
		mismatched, err := f.svc.IssueNonce(f.ctx, profile, otherWallet)
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, signSIWE(t, key, mismatched.Message))
		require.ErrorIs(t, err, business.ErrPermissionDenied)
	})
}

func (s *LinkServiceTestSuite) TestLink_RejectsExpiredNonce() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		key, wallet := newKey(t)
		profile := util.IDString()

		issued, err := f.svc.IssueNonce(f.ctx, profile, wallet)
		require.NoError(t, err)
		f.now = f.now.Add(11 * time.Minute)
		_, err = f.svc.LinkWallet(f.ctx, profile, wallet, signSIWE(t, key, issued.Message))
		require.ErrorIs(t, err, business.ErrPermissionDenied, "a stale nonce cannot link")
	})
}

func (s *LinkServiceTestSuite) TestLink_WalletMovesBetweenProfiles() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		key, wallet := newKey(t)
		profileA, profileB := util.IDString(), util.IDString()

		issued, err := f.svc.IssueNonce(f.ctx, profileA, wallet)
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profileA, wallet, signSIWE(t, key, issued.Message))
		require.NoError(t, err)

		issued, err = f.svc.IssueNonce(f.ctx, profileB, wallet)
		require.NoError(t, err)
		_, err = f.svc.LinkWallet(f.ctx, profileB, wallet, signSIWE(t, key, issued.Message))
		require.NoError(t, err)

		got, err := f.svc.LinkedWallet(f.ctx, profileB)
		require.NoError(t, err)
		require.Equal(t, wallet, got.Wallet)
		_, err = f.svc.LinkedWallet(f.ctx, profileA)
		require.ErrorIs(t, err, business.ErrNotFound, "a wallet belongs to one profile at a time")

		owner, err := f.svc.ProfileForWallet(f.ctx, common.HexToAddress(wallet).Hex())
		require.NoError(t, err)
		require.Equal(t, profileB, owner)
	})
}

func (s *LinkServiceTestSuite) TestLink_RequiresProfileAndWallet() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		_, err := f.svc.IssueNonce(f.ctx, "", "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
		require.ErrorIs(t, err, business.ErrUnauthenticated)
		_, err = f.svc.IssueNonce(f.ctx, util.IDString(), "not-a-wallet")
		require.ErrorIs(t, err, business.ErrValidation)
		_, err = f.svc.LinkWallet(f.ctx, "", "0x70997970C51812dc3A010C7d01b50e0d17dc79C8", "0x00")
		require.ErrorIs(t, err, business.ErrUnauthenticated)
	})
}
