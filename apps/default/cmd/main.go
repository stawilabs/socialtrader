package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/util"

	aconfig "github.com/stawilabs/socialtrader/apps/default/config"
	"github.com/stawilabs/socialtrader/apps/default/service/app"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/health"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// runService initializes and starts the socialtrader service with all dependencies.
func runService(ctx context.Context) error {
	// Initialize configuration
	cfg, err := config.LoadWithOIDC[aconfig.SocialTraderConfig](ctx)
	if err != nil {
		util.Log(ctx).WithError(err).Error("could not process configs")
		return err
	}

	// Validate the serving configuration (fail-fast on invalid config). The
	// setup Job carries only what setup needs (database, tenancy), not the
	// queues and upstreams the server validates, so setup skips it.
	if !frame.ShouldRunSetup(&cfg) {
		if err = cfg.Validate(); err != nil {
			util.Log(ctx).WithError(err).Error("invalid configuration")
			return err
		}
	}

	if cfg.Name() == "" {
		cfg.ServiceName = "service_socialtrader"
	}

	// Create service
	ctx, svc := frame.NewServiceWithContext(
		ctx,
		frame.WithConfig(&cfg),
		frame.WithDatastore(),
	)
	defer svc.Stop(ctx)
	log := svc.Log(ctx)

	dbManager := svc.DatastoreManager()
	dbPool := dbManager.GetPool(ctx, datastore.DefaultPoolName)

	// Readiness reflects real DB connectivity, so a pod with a dead pool is
	// pulled from rotation instead of black-holing traffic.
	svc.AddHealthCheck(health.DBChecker{Pool: dbPool})

	// Setup mode (argv "setup", DO_SETUP, or legacy argv "migrate" /
	// DO_MIGRATION) runs the one-shot setup plan and exits: SQL migrations,
	// then the permission manifests published to tenancy. It runs before the
	// outbound clients are built: they need a resolved OIDC token endpoint
	// and setup uses none of them.
	if frame.ShouldRunSetup(&cfg) {
		return runSetup(ctx, svc, &cfg)
	}

	// Runtime path only: node, chat and the pool-creator key.
	backend, err := chain.Dial(ctx, cfg.ChainRPCURL)
	if err != nil {
		log.WithError(err).Fatal("main -- could not connect to the chain")
	}
	defer backend.Close()
	// Readiness also requires the node: nothing is served without it.
	svc.AddHealthCheck(health.ChainChecker{Head: backend})

	addrs, err := chain.LoadAddresses(cfg.AddressesFile)
	if err != nil {
		log.WithError(err).Fatal("main -- could not load the deploy artifact")
	}
	if addrs.ChainID == 0 {
		addrs.ChainID = cfg.ChainID
	}

	poster, err := setupChat(ctx, cfg)
	if err != nil {
		log.WithError(err).Fatal("main -- could not set up the chat client")
	}
	creator, err := setupPoolCreator(ctx, cfg, backend, addrs)
	if err != nil {
		log.WithError(err).Fatal("main -- could not load the pool-creator key")
	}

	serviceOptions, err := app.Options(ctx, svc, &cfg, app.Deps{
		Backend: backend, Addrs: addrs, Chat: poster, Creator: creator, Version: cfg.Version(),
	})
	if err != nil {
		log.WithError(err).Fatal("main -- could not wire the service")
	}

	// Initialize the service with all options
	svc.Init(ctx, serviceOptions...)

	return svc.Run(ctx, "")
}

func main() {
	ctx := context.Background()
	if err := runService(ctx); err != nil {
		util.Log(ctx).WithError(err).Fatal("could not run service")
	}
}

// setupChat connects to chat as the service principal; an empty endpoint is
// a development posture where cards are dropped.
func setupChat(ctx context.Context, cfg aconfig.SocialTraderConfig) (chat.Poster, error) {
	if cfg.ChatServiceURI == "" {
		util.Log(ctx).Warn("main -- no chat endpoint; pool cards are dropped and CreatePool is disabled")
		return chat.Noop{}, nil
	}
	return chat.NewServiceClient(ctx, &cfg, cfg.ChatServiceURI, cfg.ChatServiceWorkloadAPITargetPath)
}

// setupPoolCreator loads the one key the service holds (POOL_CREATOR_ROLE on
// the PoolFactory); without it CreatePool is disabled.
func setupPoolCreator(
	ctx context.Context, cfg aconfig.SocialTraderConfig, backend *chain.Client, addrs chain.Addresses,
) (chain.PoolCreator, error) {
	if cfg.PoolCreatorKeyFile == "" {
		util.Log(ctx).Info("main -- no POOL_CREATOR_KEY_FILE; CreatePool is disabled")
		return nil, nil //nolint:nilnil // nil creator means the RPC is disabled
	}
	factory := addrs.Contracts["PoolFactory"]
	if !common.IsHexAddress(factory) {
		return nil, fmt.Errorf("POOL_CREATOR_KEY_FILE is set but the deploy artifact has no PoolFactory")
	}
	signer, err := chain.LoadSigner(cfg.PoolCreatorKeyFile, cfg.ChainID)
	if err != nil {
		return nil, err
	}
	util.Log(ctx).WithField("pool_creator", signer.Address().Hex()).Info("main -- pool creation enabled")
	return chain.NewFactoryWriter(backend.Raw(), backend.Endpoint(), signer, common.HexToAddress(factory)), nil
}

// setupOptions registers the setup plan: the migrate step and, when
// PERMISSIONS_REGISTRATION_URL is set, the permissions step that publishes
// the service's manifests (namespace service_socialtrader) to tenancy. Both
// steps are idempotent: applied migrations are skipped and tenancy accepts
// an unchanged manifest as a no-op.
func setupOptions(cfg *aconfig.SocialTraderConfig) []frame.Option {
	return []frame.Option{
		frame.WithSetupTask(frame.SetupTaskMigrate, func(ctx context.Context, s *frame.Service) error {
			return migrate(ctx, s.DatastoreManager(), cfg.GetDatabaseMigrationPath())
		}),
		frame.WithPermissionRegistration(app.ServiceDescriptors()...),
	}
}

// runSetup runs the setup plan for this process and exits; it never serves.
func runSetup(ctx context.Context, svc *frame.Service, cfg *aconfig.SocialTraderConfig) error {
	svc.Init(ctx, setupOptions(cfg)...)
	util.Log(ctx).WithField("steps", svc.SetupTaskNames()).Info("main -- running setup plan")
	if err := svc.RunSetupForProcess(ctx, cfg); err != nil {
		return fmt.Errorf("setup: %w", err)
	}
	util.Log(ctx).Info("main -- setup complete; exiting")
	return nil
}

// migrate applies the SQL migrations under migrationPath.
func migrate(ctx context.Context, dbManager datastore.Manager, migrationPath string) error {
	// Frame's migration scanner stores basenames, then SaveMigrationString
	// does os.Stat(basename). When WORKDIR is "/" (container default) the
	// file is not found, so frame prefixes names with "string:" and treats
	// every migration as new — re-applying SQL that already ran. Chdir into
	// the migrations directory so basename lookups succeed.
	if abs, err := filepath.Abs(migrationPath); err == nil {
		if chdirErr := os.Chdir(abs); chdirErr != nil {
			util.Log(ctx).WithError(chdirErr).WithField("path", abs).
				Warn("main -- could not chdir to migration path; string: migration duplicates may appear")
		} else {
			migrationPath = "."
		}
	}
	return repository.Migrate(ctx, dbManager, migrationPath)
}
