package tests

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/frametests"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/frametests/deps/testpostgres"
	"github.com/pitabwire/frame/v3/workerpool"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"

	iconfig "github.com/stawilabs/socialtrader/apps/default/config"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
)

const PostgresqlDBImage = "postgres:latest"

const (
	DefaultRandomStringLength = 8

	startupDelay = 200 * time.Millisecond
)

// BaseTestSuite starts one Postgres container for the suite and hands each
// test a Frame service on its own randomised database.
type BaseTestSuite struct {
	frametests.FrameBaseTestSuite
}

// MigrationPath returns the absolute path to the SQL migration directory.
func MigrationPath() string {
	return migrationPath()
}

// migrationPath returns the absolute path to the SQL migration directory.
// Uses runtime.Caller to resolve relative to this source file, so it works
// regardless of which test package's working directory is active.
func migrationPath() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "migrations", "0001")
}

func initResources(_ context.Context) []definition.TestResource {
	pg := testpostgres.NewWithOpts("service_socialtrader",
		definition.WithUserName("ant"),
		definition.WithImageName(PostgresqlDBImage),
		definition.WithEnableLogging(false))

	return []definition.TestResource{pg}
}

func (bs *BaseTestSuite) SetupSuite() {
	bs.InitResourceFunc = initResources
	bs.FrameBaseTestSuite.SetupSuite()
}

// CreateService builds and runs a Frame service against a fresh database.
// opts are applied on top of the datastore (queues, events, handlers a
// test needs), with mem:// queues as the default transport.
func (bs *BaseTestSuite) CreateService(
	t *testing.T,
	depOpts *definition.DependencyOption,
	opts ...frame.Option,
) (context.Context, *frame.Service) {
	return bs.CreateServiceWith(t, depOpts, frametests.WithNoopDriver(),
		func(context.Context, *frame.Service) []frame.Option { return opts })
}

// CreateServiceWith is CreateService with an explicit server driver and a
// builder that sees the service before Init (the app wiring needs its
// managers). Use frametests.WithHTTPTestDriver to serve HTTP in a test.
func (bs *BaseTestSuite) CreateServiceWith(
	t *testing.T,
	depOpts *definition.DependencyOption,
	driver frame.Option,
	build func(ctx context.Context, svc *frame.Service) []frame.Option,
) (context.Context, *frame.Service) {
	t.Setenv("OTEL_TRACES_EXPORTER", "none")

	ctx := t.Context()
	cfg, err := config.FromEnv[iconfig.SocialTraderConfig]()
	require.NoError(t, err)

	cfg.LogLevel = "debug"
	cfg.DatabaseMigrate = true
	cfg.RunServiceSecurely = false
	cfg.ServerPort = ""

	res := depOpts.ByIsDatabase(ctx)
	testDS, cleanup, err0 := res.GetRandomisedDS(t.Context(), depOpts.Prefix())
	require.NoError(t, err0)

	t.Cleanup(func() {
		cleanup(t.Context())
	})

	cfg.DatabaseTraceQueries = true
	// Migration advisory lock needs a second connection (frame >= v1.95).
	cfg.DatabaseMaxOpenConnections = 5
	cfg.DatabaseMaxIdleConnections = 1
	cfg.DatabasePrimaryURL = []string{testDS.String()}

	ctx, svc := frame.NewServiceWithContext(t.Context(),
		frame.WithName("socialtrader tests"),
		frame.WithConfig(&cfg),
		driver,
		frame.WithDatastore())

	dbManager := svc.DatastoreManager()

	err = repository.Migrate(ctx, dbManager, migrationPath())
	require.NoError(t, err)

	// Register queue handlers and event handlers BEFORE Run() so subscribers
	// start during initServer with handlers already registered.
	svc.Init(ctx, build(ctx, svc)...)

	// WithNoopDriver (frame v2.0.3+), Run returns after startups complete
	// without shutting down queues/workerpool — keep service alive until Stop.
	require.NoError(t, svc.Run(ctx, ""))

	t.Cleanup(func() {
		bg := context.Background()
		svc.Stop(bg)
		if dbMan := svc.DatastoreManager(); dbMan != nil {
			dbMan.Close(bg)
		}
	})

	// Give queue listeners a beat before emitting work.
	time.Sleep(startupDelay)

	return ctx, svc
}

// GetRepoDeps is a helper to create repository dependencies.
func (bs *BaseTestSuite) GetRepoDeps(ctx context.Context, svc *frame.Service) (workerpool.Manager, pool.Pool) {
	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	return workMan, dbPool
}

func (bs *BaseTestSuite) TearDownSuite() {
	bs.FrameBaseTestSuite.TearDownSuite()
}

// WithTestDependencies Creates subtests with each known DependencyOption.
func (bs *BaseTestSuite) WithTestDependencies(
	t *testing.T,
	testFn func(t *testing.T, dep *definition.DependencyOption),
) {
	options := []*definition.DependencyOption{
		definition.NewDependancyOption(
			"default",
			util.RandomAlphaNumericString(DefaultRandomStringLength),
			bs.Resources(),
		),
	}

	frametests.WithTestDependencies(t, options, testFn)
}
