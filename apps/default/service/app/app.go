// Package app wires the socialtrader service: repositories, business
// services, Connect handlers, the chat fact subscriber, the card event
// handler and the indexer. main.go builds the real dependencies (node
// connection, chat client, signer) and hands them here; tests hand fakes.
package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/otelconnect"
	acommon "github.com/antinvestor/common/v3"
	"github.com/antinvestor/common/v3/permissions"
	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"
	connectInterceptors "github.com/pitabwire/frame/v3/security/interceptors/connect"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"google.golang.org/protobuf/reflect/protoreflect"

	aconfig "github.com/stawilabs/socialtrader/apps/default/config"
	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/events"
	"github.com/stawilabs/socialtrader/apps/default/service/handlers"
	"github.com/stawilabs/socialtrader/apps/default/service/metrics"
	"github.com/stawilabs/socialtrader/apps/default/service/queues"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/spec"
	"github.com/stawilabs/socialtrader/pkg/chain"
	"github.com/stawilabs/socialtrader/pkg/connectserver"
	"github.com/stawilabs/socialtrader/pkg/httpx"
)

// Edge defaults: the limiter is per client over the whole surface.
const (
	defaultRateLimitRPS   = 30
	defaultRateLimitBurst = 60
	defaultMaxVisitors    = 10_000
)

// NamespaceTenancyAccess is the Keto namespace of tenancy membership.
const NamespaceTenancyAccess = "tenancy_access"

// Deps are the outside-world dependencies of the service.
type Deps struct {
	// Backend is the node connection (chain.Dial in production).
	Backend chain.Backend
	// Addrs is the deploy artifact.
	Addrs chain.Addresses
	// Chat posts cards; chat.Noop when the deployment has no chat.
	Chat chat.Poster
	// Creator sends PoolFactory.createPool; nil disables CreatePool.
	Creator chain.PoolCreator
	// Version is reported in the agent doc.
	Version string
}

// ServiceDescriptors are the Connect services whose permission manifests
// this service owns (namespace service_socialtrader).
func ServiceDescriptors() []protoreflect.ServiceDescriptor {
	return []protoreflect.ServiceDescriptor{
		socialtraderv1.File_socialtrader_v1_markets_proto.Services().ByName("MarketService"),
		socialtraderv1.File_socialtrader_v1_pools_proto.Services().ByName("PoolService"),
		socialtraderv1.File_socialtrader_v1_trading_proto.Services().ByName("TradingService"),
		socialtraderv1.File_socialtrader_v1_links_proto.Services().ByName("LinkService"),
	}
}

// Options builds every runtime frame option: the HTTP handler (Connect
// services, agent JSON, OpenAPI), the chat fact subscriber, the card event
// handler and the indexer background consumer. It loads the market catalog.
func Options(ctx context.Context, svc *frame.Service, cfg *aconfig.SocialTraderConfig, deps Deps) ([]frame.Option, error) {
	if deps.Chat == nil {
		deps.Chat = chat.Noop{}
	}
	meters := metrics.New()
	workMan := svc.WorkManager()
	eventsMan := svc.EventsManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)

	marketRepo := repository.NewMarketRepository(ctx, dbPool, workMan)
	poolRepo := repository.NewPoolRepository(ctx, dbPool, workMan)
	membershipRepo := repository.NewPoolMembershipRepository(ctx, dbPool, workMan)
	eventRepo := repository.NewPoolEventRepository(ctx, dbPool, workMan)
	navRepo := repository.NewNavSnapshotRepository(ctx, dbPool, workMan)
	fillRepo := repository.NewFillRepository(ctx, dbPool, workMan)
	cursorRepo := repository.NewIndexCursorRepository(ctx, dbPool, workMan)
	linkRepo := repository.NewWalletLinkRepository(ctx, dbPool, workMan)
	nonceRepo := repository.NewLinkNonceRepository(ctx, dbPool, workMan)
	factRepo := repository.NewChatFactRepository(ctx, dbPool, workMan)

	markets := business.NewMarketService(marketRepo)
	if err := markets.LoadFromAddresses(ctx, deps.Addrs); err != nil {
		return nil, fmt.Errorf("load markets: %w", err)
	}
	preparer, err := chain.NewPreparer(deps.Addrs)
	if err != nil {
		return nil, fmt.Errorf("preparer: %w", err)
	}
	readers, books, err := bookReaders(ctx, deps, markets)
	if err != nil {
		return nil, err
	}
	trading := business.NewTradingService(markets, deps.Addrs, preparer, readers)

	pools := business.NewPoolService(business.PoolRepos{
		Pools: poolRepo, Memberships: membershipRepo, Navs: navRepo, Links: linkRepo,
		Reservations: repository.NewRoomReservationRepository(ctx, dbPool, workMan),
	}, markets, preparer, deps.Backend, cfg.IndexerReorgDepth)
	pools.SetPoolReader(chain.NewPoolReader(deps.Backend))
	pools.SetERC20Reader(chain.NewERC20Reader(deps.Backend))
	pools.SetChat(deps.Chat)
	if deps.Creator != nil {
		pools.SetCreator(deps.Creator)
	}

	siweDomain, siweURI, err := cfg.SIWEOrigin()
	if err != nil {
		return nil, err
	}
	links := business.NewLinkService(business.LinkDeps{Links: linkRepo, Nonces: nonceRepo}, siweDomain, siweURI, cfg.ChainID)

	cards := business.NewCards(poolRepo, pools, deps.Chat, time.Duration(cfg.NavCardIntervalSeconds)*time.Second)
	link := business.NewChatLink(business.ChatLinkDeps{
		Facts: factRepo, Pools: poolRepo, PoolService: pools, Poster: deps.Chat, Metrics: meters,
	})
	solvency := business.NewSolvencyMonitor(trading, meters)

	indexer := business.NewIndexer(deps.Backend, business.IndexerConfig{
		ChainID:    cfg.ChainID,
		Factory:    common.HexToAddress(deps.Addrs.Contracts["PoolFactory"]),
		Books:      books,
		ReorgDepth: cfg.IndexerReorgDepth,
		StartBlock: cfg.IndexerStartBlock,
	}, business.IndexerRepos{
		Store: repository.NewIndexStore(dbPool), Pools: poolRepo, Memberships: membershipRepo,
		Events: eventRepo, Navs: navRepo, Fills: fillRepo, Cursors: cursorRepo,
	}, eventsMan)
	indexer.SetMetrics(meters)

	handler, err := connectHandler(ctx, svc, connectDeps{
		markets: markets, trading: trading, pools: pools, links: links,
		agent: handlers.AgentDeps{Markets: markets, Addrs: deps.Addrs, Version: deps.Version,
			CanCreatePool: deps.Creator != nil},
	})
	if err != nil {
		return nil, err
	}
	handler, err = edge(cfg, handler)
	if err != nil {
		return nil, err
	}

	opts := []frame.Option{
		frame.WithHTTPHandler(handler),
		frame.WithRegisterEvents(events.NewPoolCardsHandler(cards, eventRepo)),
		// frame takes one background consumer: the indexer and the solvency
		// monitor run under it together.
		frame.WithBackgroundConsumer(func(ctx context.Context) error {
			return business.RunAll(ctx,
				func(ctx context.Context) error {
					return indexer.Run(ctx, time.Duration(cfg.IndexerPollSeconds)*time.Second)
				},
				func(ctx context.Context) error { return solvency.Run(ctx, 0) },
			)
		}),
	}
	if strings.HasPrefix(cfg.QueueChatRoomEventsURI, "mem://") {
		// The in-memory driver needs the topic before a subscriber binds to it.
		opts = append(opts, frame.WithRegisterPublisher(cfg.QueueChatRoomEventsName, cfg.QueueChatRoomEventsURI))
	}
	opts = append(opts, frame.WithRegisterSubscriber(
		cfg.QueueChatRoomEventsName, cfg.QueueChatRoomEventsURI, queues.NewChatFactsHandler(link, meters)))
	return opts, nil
}

// edge wraps the mux with the exact CORS allowlist and the proxy-aware
// rate limiter.
func edge(cfg *aconfig.SocialTraderConfig, h http.Handler) (http.Handler, error) {
	trusted, err := httpx.ParseCIDRs(cfg.TrustedProxyCIDRs)
	if err != nil {
		return nil, err
	}
	var origins []string
	for _, o := range strings.Split(cfg.CORSOrigins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	limiter := httpx.NewRateLimiter(defaultRateLimitRPS, defaultRateLimitBurst, trusted, defaultMaxVisitors)
	return limiter.Middleware(httpx.NewCORS(origins)(h)), nil
}

// bookReaders builds one reader per market with a book, over the shared backend.
func bookReaders(
	ctx context.Context, deps Deps, markets *business.MarketService,
) (map[string]business.BookReader, map[string]common.Address, error) {
	readers := map[string]business.BookReader{}
	books := map[string]common.Address{}
	vault := deps.Addrs.Contracts["AssetVault"]
	list, err := markets.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range list {
		if !common.IsHexAddress(m.OrderBook) || !common.IsHexAddress(vault) {
			util.Log(ctx).WithField("market", m.GetID()).Warn("app -- market has no book or vault address; no reader")
			continue
		}
		r, rerr := chain.NewReader(deps.Backend, m.OrderBook, vault)
		if rerr != nil {
			return nil, nil, fmt.Errorf("reader for %s: %w", m.GetID(), rerr)
		}
		readers[m.GetID()] = r
		books[m.GetID()] = common.HexToAddress(m.OrderBook)
	}
	return readers, books, nil
}

type connectDeps struct {
	markets *business.MarketService
	trading *business.TradingService
	pools   *business.PoolService
	links   *business.LinkService
	agent   handlers.AgentDeps
}

// connectHandler builds the Connect server with frame's interceptor chain,
// the agent JSON routes and the OpenAPI document.
func connectHandler(ctx context.Context, svc *frame.Service, d connectDeps) (http.Handler, error) {
	securityMan := svc.SecurityManager()
	auth := securityMan.GetAuthorizer(ctx)

	public := map[string]bool{}
	procMap := map[string][]string{}
	namespace := ""
	for _, sd := range ServiceDescriptors() {
		svcPerms := permissions.ForService(sd)
		if namespace == "" {
			namespace = svcPerms.Namespace
		}
		methods := sd.Methods()
		for i := range methods.Len() {
			md := methods.Get(i)
			perm := permissions.ForMethod(md)
			procedure := "/" + string(sd.FullName()) + "/" + string(md.Name())
			if perm.AllowUnauthenticated {
				public[procedure] = true
				continue
			}
			if len(perm.Permissions) > 0 {
				procMap[procedure] = perm.Permissions
			}
		}
	}

	tenancyAccessInterceptor := connectInterceptors.NewTenancyAccessInterceptor(
		authorizer.NewTenancyAccessChecker(auth, NamespaceTenancyAccess))
	functionAccessInterceptor := connectInterceptors.NewFunctionAccessInterceptor(
		authorizer.NewFunctionChecker(auth, namespace), procMap)

	// Public procedures (reads and prepares, where the wallet signature is
	// the authority) skip the tenancy and permission checks; a presented
	// token is still verified.
	interceptors, err := buildInterceptors(securityMan.GetAuthenticator(ctx), public,
		skipForPublic(public, tenancyAccessInterceptor),
		skipForPublic(public, functionAccessInterceptor),
		connectserver.ErrorInterceptor())
	if err != nil {
		return nil, fmt.Errorf("interceptors: %w", err)
	}

	server := connect.NewServer(interceptors...)
	socialtraderv1connect.RegisterMarketServiceHandler(server, handlers.NewMarketsServer(d.markets, d.trading))
	socialtraderv1connect.RegisterTradingServiceHandler(server, handlers.NewTradingServer(d.trading))
	socialtraderv1connect.RegisterPoolServiceHandler(server, handlers.NewPoolsServer(d.pools))
	socialtraderv1connect.RegisterLinkServiceHandler(server, handlers.NewLinksServer(d.links))

	mux := http.NewServeMux()
	connectserver.Mount(mux, server, connectserver.SocialTrader())
	handlers.RegisterAgentRoutes(mux, d.agent)
	mux.Handle("/openapi.yaml", acommon.NewOpenAPIHandler(spec.OpenAPI, nil))
	return mux, nil
}

// skipForPublic bypasses inner for public procedures.
func skipForPublic(public map[string]bool, inner connect.ServerInterceptor) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		guarded := inner(next)
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if public[spec.Procedure] {
				return next(ctx, spec, stream)
			}
			return guarded(ctx, spec, stream)
		}
	}
}

// buildInterceptors is frame's DefaultList (otelconnect first, then
// validation, authentication and the tenancy claims binder) built here so
// the authentication and claims stages are known by construction rather than
// by position: both are wrapped so a public procedure called without an
// Authorization header proceeds anonymously, while any presented token is
// still authenticated. extras follow, the error interceptor last.
func buildInterceptors(
	authn security.Authenticator, public map[string]bool, extras ...connect.ServerInterceptor,
) ([]connect.ServerInterceptor, error) {
	otel, err := otelconnect.NewServerInterceptor()
	if err != nil {
		return nil, err
	}
	list := []connect.ServerInterceptor{
		otel,
		connectInterceptors.NewValidationInterceptor(),
		anonymousForPublic(public, connectInterceptors.NewAuthInterceptor(authn)),
		anonymousForPublic(public, tenancy.NewClaimsInterceptor()),
	}
	return append(list, extras...), nil
}

// anonymousForPublic bypasses inner for a public procedure called without an
// Authorization header; everything else goes through inner.
func anonymousForPublic(public map[string]bool, inner connect.ServerInterceptor) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		guarded := inner(next)
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if public[spec.Procedure] {
				if info, ok := connect.CallInfoForServerContext(ctx); ok && info.RequestHeader().Get("Authorization") == "" {
					return next(ctx, spec, stream)
				}
			}
			return guarded(ctx, spec, stream)
		}
	}
}
