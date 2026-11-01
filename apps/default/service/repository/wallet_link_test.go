package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

type WalletLinkRepositoryTestSuite struct {
	tests.BaseTestSuite
}

func TestWalletLinkRepositoryTestSuite(t *testing.T) {
	suite.Run(t, new(WalletLinkRepositoryTestSuite))
}

func (s *WalletLinkRepositoryTestSuite) withRepos(
	testFunc func(t *testing.T, ctx context.Context, links repository.WalletLinkRepository,
		nonces repository.LinkNonceRepository),
) {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		testFunc(t, ctx,
			repository.NewWalletLinkRepository(ctx, dbPool, workMan),
			repository.NewLinkNonceRepository(ctx, dbPool, workMan))
	})
}

const (
	walletOne = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	walletTwo = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
)

func (s *WalletLinkRepositoryTestSuite) TestWalletLink_LinkReplacesBothSides() {
	s.withRepos(func(t *testing.T, ctx context.Context, links repository.WalletLinkRepository,
		_ repository.LinkNonceRepository) {
		profileA, profileB := util.IDString(), util.IDString()

		linkA, err := links.Link(ctx, profileA, walletOne)
		require.NoError(t, err)
		require.Equal(t, profileA, linkA.ProfileID)

		// Same profile, new wallet: the old wallet is unlinked.
		_, err = links.Link(ctx, profileA, walletTwo)
		require.NoError(t, err)
		_, err = links.GetByWallet(ctx, walletOne)
		require.Error(t, err)
		require.True(t, data.ErrorIsNoRows(err), "wallet one must no longer be linked, got %v", err)

		// Another profile claims wallet two: profile A ends with no link.
		_, err = links.Link(ctx, profileB, walletTwo)
		require.NoError(t, err)
		_, err = links.GetByProfile(ctx, profileA)
		require.True(t, data.ErrorIsNoRows(err), "profile A must have no link, got %v", err)

		byWallet, err := links.GetByWallet(ctx, walletTwo)
		require.NoError(t, err)
		require.Equal(t, profileB, byWallet.ProfileID)
		byProfile, err := links.GetByProfile(ctx, profileB)
		require.NoError(t, err)
		require.Equal(t, walletTwo, byProfile.Wallet, "wallets are stored in EIP-55 form")

		// Lookups are case-insensitive.
		lower, err := links.GetByWallet(ctx, "0xf39fd6e51aad88f6f4ce6ab8827279cfffb92266")
		require.NoError(t, err)
		require.Equal(t, profileB, lower.ProfileID)
	})
}

func (s *WalletLinkRepositoryTestSuite) TestLinkNonce_ConsumeOnce() {
	s.withRepos(func(t *testing.T, ctx context.Context, _ repository.WalletLinkRepository,
		nonces repository.LinkNonceRepository) {
		// Expiry is judged against the clock the caller passes, never the wall
		// clock, so a service with an injected clock (and its tests) stays
		// consistent with the store at any time of day.
		clock := time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC)
		profile := util.IDString()
		live := &models.LinkNonce{Nonce: util.RandomAlphaNumericString(16), ProfileID: profile,
			Message: "sign me", ExpiresAt: clock.Add(10 * time.Minute)}
		require.NoError(t, nonces.Create(ctx, live))
		expired := &models.LinkNonce{Nonce: util.RandomAlphaNumericString(16), ProfileID: profile,
			Message: "too late", ExpiresAt: clock.Add(-time.Minute)}
		require.NoError(t, nonces.Create(ctx, expired))

		got, err := nonces.Consume(ctx, live.Nonce, profile, clock)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, "sign me", got.Message)

		got, err = nonces.Consume(ctx, live.Nonce, profile, clock)
		require.NoError(t, err)
		require.Nil(t, got, "a nonce is consumed once")

		got, err = nonces.Consume(ctx, expired.Nonce, profile, clock)
		require.NoError(t, err)
		require.Nil(t, got, "a nonce expired at the caller's clock cannot be consumed")

		foreign := &models.LinkNonce{Nonce: util.RandomAlphaNumericString(16), ProfileID: util.IDString(),
			Message: "mine", ExpiresAt: clock.Add(10 * time.Minute)}
		require.NoError(t, nonces.Create(ctx, foreign))
		got, err = nonces.Consume(ctx, foreign.Nonce, profile, clock)
		require.NoError(t, err)
		require.Nil(t, got, "a nonce issued to another profile cannot be consumed")
	})
}

func (s *WalletLinkRepositoryTestSuite) TestLinkNonce_ConsumeLatestUsesTheCallersClock() {
	s.withRepos(func(t *testing.T, ctx context.Context, _ repository.WalletLinkRepository,
		nonces repository.LinkNonceRepository) {
		clock := time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC)
		profile := util.IDString()
		wallet := "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
		row := &models.LinkNonce{Nonce: util.RandomAlphaNumericString(16), ProfileID: profile, Wallet: wallet,
			Message: "latest", ExpiresAt: clock.Add(10 * time.Minute)}
		require.NoError(t, nonces.Create(ctx, row))

		got, err := nonces.ConsumeLatest(ctx, profile, wallet, clock.Add(11*time.Minute))
		require.NoError(t, err)
		require.Nil(t, got, "past the expiry on the caller's clock there is nothing to consume")

		got, err = nonces.ConsumeLatest(ctx, profile, wallet, clock.Add(time.Minute))
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, "latest", got.Message)
	})
}
