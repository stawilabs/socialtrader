package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/handlers"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/pkg/chain"
	"github.com/stawilabs/socialtrader/pkg/connectserver"
)

// Without claims in the context (no authentication interceptor in this
// in-memory server) every profile-bound procedure must refuse before it
// touches any dependency: the services are built with nil repositories.
func TestHandlers_ProfileBoundProceduresRefuseAnonymousCallers(t *testing.T) {
	links := business.NewLinkService(business.LinkDeps{}, "localhost", "http://localhost", 31337)
	preparer, err := chain.NewPreparer(testAddrs())
	require.NoError(t, err)
	pools := business.NewPoolService(business.PoolRepos{},
		&fakeCatalog{markets: map[string]*models.Market{}}, preparer, nil, 10)

	server := connect.NewServer(connectserver.ErrorInterceptor())
	socialtraderv1connect.RegisterLinkServiceHandler(server, handlers.NewLinksServer(links))
	socialtraderv1connect.RegisterPoolServiceHandler(server, handlers.NewPoolsServer(pools))
	mux := http.NewServeMux()
	connectserver.Mount(mux, server, connectserver.SocialTrader())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cli := connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL))
	linkCli := socialtraderv1connect.NewLinkServiceClient(cli)
	poolCli := socialtraderv1connect.NewPoolServiceClient(cli)

	calls := map[string]func() error{
		"IssueNonce": func() error {
			_, err := linkCli.IssueNonce(t.Context(), &socialtraderv1.IssueNonceRequest{Wallet: memberAddr})
			return err
		},
		"LinkWallet": func() error {
			_, err := linkCli.LinkWallet(t.Context(), &socialtraderv1.LinkWalletRequest{Wallet: memberAddr, Signature: "0x00"})
			return err
		},
		"GetLinkedWallet": func() error {
			_, err := linkCli.GetLinkedWallet(t.Context(), &socialtraderv1.GetLinkedWalletRequest{})
			return err
		},
		"CreatePool": func() error {
			_, err := poolCli.CreatePool(t.Context(), &socialtraderv1.CreatePoolRequest{RoomRef: "room-1", MarketId: "S_USDC"})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "%s: %v", name, err)
		})
	}
}
