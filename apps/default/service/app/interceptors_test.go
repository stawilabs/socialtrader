package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pitabwire/frame/v3/security"
	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/pkg/connectserver"
)

// fakeAuthenticator accepts exactly one token and puts a profile in the claims.
type fakeAuthenticator struct{ token string }

func (f fakeAuthenticator) Authenticate(ctx context.Context, jwtToken string, _ ...security.AuthOption) (context.Context, error) {
	if jwtToken != f.token {
		return nil, errors.New("bad token")
	}
	claims := &security.AuthenticationClaims{}
	claims.Subject = "profile-1"
	return claims.ClaimsToContext(ctx), nil
}

// bearerTransport adds an Authorization header to every request.
type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if b.token != "" {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return b.base.RoundTrip(r)
}

// echoMarkets answers ListMarkets with the caller's profile as a market id,
// so a test can see whether claims reached the handler.
type echoMarkets struct {
	socialtraderv1connect.UnimplementedMarketServiceHandler
}

func (echoMarkets) ListMarkets(ctx context.Context, _ *socialtraderv1.ListMarketsRequest) (*socialtraderv1.ListMarketsResponse, error) {
	return &socialtraderv1.ListMarketsResponse{Markets: []*socialtraderv1.Market{
		{Id: "profile:" + security.ClaimsFromContext(ctx).GetProfileID()},
	}}, nil
}

func (echoMarkets) GetBook(ctx context.Context, _ *socialtraderv1.GetBookRequest) (*socialtraderv1.GetBookResponse, error) {
	return &socialtraderv1.GetBookResponse{BestBid: "profile:" + security.ClaimsFromContext(ctx).GetProfileID()}, nil
}

func TestInterceptors_PublicProceduresBypassAuthOnlyWithoutAToken(t *testing.T) {
	public := map[string]bool{"/socialtrader.v1.MarketService/ListMarkets": true}
	extraCalls := 0
	extra := func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			extraCalls++
			return next(ctx, spec, stream)
		}
	}
	interceptors, err := buildInterceptors(fakeAuthenticator{token: "good"}, public, skipForPublic(public, extra),
		connectserver.ErrorInterceptor())
	require.NoError(t, err)

	server := connect.NewServer(interceptors...)
	socialtraderv1connect.RegisterMarketServiceHandler(server, echoMarkets{})
	mux := http.NewServeMux()
	connectserver.Mount(mux, server, connectserver.SocialTrader())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client := func(token string) socialtraderv1connect.MarketServiceClient {
		httpClient := &http.Client{Transport: bearerTransport{token: token, base: srv.Client().Transport}}
		return socialtraderv1connect.NewMarketServiceClient(connect.NewClient(
			connecthttp.NewTransport(httpClient, srv.URL)))
	}

	// Public, no token: served anonymously, guarded extras skipped.
	res, err := client("").ListMarkets(t.Context(), &socialtraderv1.ListMarketsRequest{})
	require.NoError(t, err)
	require.Equal(t, "profile:", res.GetMarkets()[0].GetId())
	require.Zero(t, extraCalls)

	// Public, valid token: authenticated, claims reach the handler.
	res, err = client("good").ListMarkets(t.Context(), &socialtraderv1.ListMarketsRequest{})
	require.NoError(t, err)
	require.Equal(t, "profile:profile-1", res.GetMarkets()[0].GetId())

	// Public, bad token: a presented credential is always checked.
	_, err = client("bad").ListMarkets(t.Context(), &socialtraderv1.ListMarketsRequest{})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	// Not public, no token: refused; with a token the guarded extra runs.
	_, err = client("").GetBook(t.Context(), &socialtraderv1.GetBookRequest{MarketId: "x"})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	book, err := client("good").GetBook(t.Context(), &socialtraderv1.GetBookRequest{MarketId: "x"})
	require.NoError(t, err)
	require.Equal(t, "profile:profile-1", book.GetBestBid())
	require.Equal(t, 1, extraCalls)
}
