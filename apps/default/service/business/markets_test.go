package business_test

import (
	"testing"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

type MarketServiceTestSuite struct {
	tests.BaseTestSuite
}

func TestMarketServiceTestSuite(t *testing.T) {
	suite.Run(t, new(MarketServiceTestSuite))
}

func (s *MarketServiceTestSuite) TestMarkets_ListReturnsActiveOnly() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		repo := repository.NewMarketRepository(ctx, dbPool, workMan)
		markets := business.NewMarketService(repo)

		addrs := testAddrs()
		addrs.Markets = map[string]chain.Market{
			"S_USDC":    {MarketID: "0xaaaa", Base: "wS", Quote: "USDC", OrderBook: bookAddr},
			"WETH_USDC": {MarketID: "0xbbbb", Base: "WETH", Quote: "USDC", OrderBook: "0x6666666666666666666666666666666666666666"},
		}
		require.NoError(t, markets.LoadFromAddresses(ctx, addrs))

		retired := &models.Market{Symbol: "OLD/USDC", MarketID: "0xcccc", OrderBook: bookAddr, Active: false}
		retired.ID = "OLD_USDC"
		require.NoError(t, repo.Upsert(ctx, retired))

		list, err := markets.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2)
		for _, m := range list {
			require.True(t, m.Active)
			require.NotEqual(t, "OLD_USDC", m.GetID())
		}

		got, err := markets.Get(ctx, "S_USDC")
		require.NoError(t, err)
		require.Equal(t, "S/USDC", got.Symbol)
		require.Equal(t, wsAddr, got.Base, "token symbols resolve to contract addresses")
		require.Equal(t, usdcAddr, got.Quote)
		require.Equal(t, uint8(18), got.BaseDecimals)
		require.Equal(t, uint8(6), got.QuoteDecimals)

		_, err = markets.Get(ctx, "OLD_USDC")
		require.ErrorIs(t, err, business.ErrNotFound, "an inactive market is not served")
		_, err = markets.Get(ctx, "MISSING")
		require.ErrorIs(t, err, business.ErrNotFound)

		// Loading again is idempotent.
		require.NoError(t, markets.LoadFromAddresses(ctx, addrs))
		list, err = markets.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2)
	})
}
