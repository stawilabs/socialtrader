package handlers

import (
	"context"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// TradingServer serves TradingService.
type TradingServer struct {
	trading *business.TradingService

	socialtraderv1connect.UnimplementedTradingServiceHandler
}

// NewTradingServer creates the TradingService handler.
func NewTradingServer(trading *business.TradingService) *TradingServer {
	return &TradingServer{trading: trading}
}

// PrepareTx builds unsigned calldata for an intent.
func (s *TradingServer) PrepareTx(
	ctx context.Context, req *socialtraderv1.PrepareTxRequest,
) (*socialtraderv1.PreparedTx, error) {
	if req.GetIntent() == "" {
		return nil, invalidArgument("intent is required")
	}
	tx, err := s.trading.Prepare(ctx, req.GetIntent(), req.GetParams())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return preparedToAPI(tx), nil
}

// GetPortfolio returns a wallet's vault balances.
func (s *TradingServer) GetPortfolio(
	ctx context.Context, req *socialtraderv1.GetPortfolioRequest,
) (*socialtraderv1.GetPortfolioResponse, error) {
	balances, err := s.trading.Portfolio(ctx, req.GetWallet())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*socialtraderv1.Balance, 0, len(balances))
	for _, b := range balances {
		out = append(out, &socialtraderv1.Balance{
			Token: b.Token, Symbol: b.Symbol,
			Free: b.Balance.Free, Reserved: b.Balance.Reserved, Claimable: b.Balance.Claimable,
		})
	}
	return &socialtraderv1.GetPortfolioResponse{Wallet: req.GetWallet(), Balances: out}, nil
}

// GetSolvency compares vault holdings to liabilities.
func (s *TradingServer) GetSolvency(
	ctx context.Context, _ *socialtraderv1.GetSolvencyRequest,
) (*socialtraderv1.GetSolvencyResponse, error) {
	reports, ok, err := s.trading.Solvency(ctx)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*socialtraderv1.SolvencyReport, 0, len(reports))
	for _, r := range reports {
		out = append(out, &socialtraderv1.SolvencyReport{
			Token: r.Token, Held: r.Held, UserLiability: r.UserLiability, ProtocolFees: r.ProtocolFees,
			TotalOwed: r.TotalOwed, Ok: r.OK, Divergence: r.Divergence,
		})
	}
	return &socialtraderv1.GetSolvencyResponse{Ok: ok, Tokens: out}, nil
}

func preparedToAPI(tx chain.PreparedTx) *socialtraderv1.PreparedTx {
	return &socialtraderv1.PreparedTx{
		To: tx.To, Data: tx.Data, Value: tx.Value, ChainId: tx.ChainID, Description: tx.Description,
	}
}
