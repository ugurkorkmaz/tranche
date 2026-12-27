package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/simulator"
)

// Server runs the gRPC server and gRPC-Gateway HTTP server in one process.
type Server struct {
	cfg          Config
	db           *pgxpool.Pool
	grpcServer   *grpc.Server
	gatewayMux   *runtime.ServeMux
	httpServer   *http.Server
	healthServer *health.Server
	grpcListener net.Listener
	httpListener net.Listener
	gatewayConn  *grpc.ClientConn
	simDB        *pgxpool.Pool
	errorCh      chan error
	started      bool
}

// NewServer builds the gRPC server, Gateway mux, health service, and
// interceptors without opening listeners yet.
func NewServer(cfg Config, db *pgxpool.Pool) (*Server, error) {
	if db == nil {
		return nil, fmt.Errorf("api: database pool is required")
	}
	if strings.TrimSpace(cfg.GRPCAddr) == "" || strings.TrimSpace(cfg.HTTPAddr) == "" {
		return nil, fmt.Errorf("api: grpc and http addresses are required")
	}
	if err := validateAuthListenerBinding(cfg); err != nil {
		return nil, err
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 15 * time.Second
	}
	authenticator, err := NewAuthenticator(cfg)
	if err != nil {
		return nil, err
	}
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(NewUnaryInterceptor(InterceptorConfig{
		DB:       db,
		Timeout:  cfg.RequestTimeout,
		Auth:     authenticator,
		DemoMode: cfg.DemoMode,
	})))
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", grpc_health_v1.HealthCheckResponse_SERVING)
	grpc_health_v1.RegisterHealthServer(grpcServer, healthServer)

	gatewayMux := runtime.NewServeMux(
		runtime.WithErrorHandler(HTTPErrorHandler),
		runtime.WithIncomingHeaderMatcher(func(key string) (string, bool) {
			switch strings.ToLower(key) {
			case "authorization":
				return "authorization", true
			case "x-request-id":
				return "x-request-id", true
			default:
				return runtime.DefaultHeaderMatcher(key)
			}
		}),
		runtime.WithMarshalerOption(runtime.MIMEWildcard, &runtime.JSONPb{
			MarshalOptions: protojson.MarshalOptions{
				UseProtoNames:   true,
				EmitUnpopulated: true,
			},
			UnmarshalOptions: protojson.UnmarshalOptions{
				DiscardUnknown: true,
			},
		}),
	)
	if err := gatewayMux.HandlePath("GET", "/healthz", func(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}); err != nil {
		return nil, fmt.Errorf("api: register health route: %w", err)
	}
	if err := registerDocsRoutes(gatewayMux); err != nil {
		return nil, err
	}

	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		return nil, fmt.Errorf("api: create policy engine: %w", err)
	}
	var simDB *pgxpool.Pool
	if cfg.DemoMode && strings.TrimSpace(cfg.SimDatabaseURL) != "" {
		mainURLs := []struct {
			name string
			url  string
		}{
			{"TRANCHE_DATABASE_URL", cfg.DatabaseURL},
			{simulator.EnvMigrationDatabase, os.Getenv(simulator.EnvMigrationDatabase)},
		}
		for _, main := range mainURLs {
			if strings.TrimSpace(main.url) == "" {
				continue
			}
			same, err := simulator.SameDatabase(cfg.SimDatabaseURL, main.url)
			if err != nil {
				return nil, fmt.Errorf("api: parse %s: %w", main.name, err)
			}
			if same {
				return nil, fmt.Errorf(
					"api: TRANCHE_SIM_DATABASE_URL must differ from %s", main.name,
				)
			}
		}
		simPool, err := pgxpool.New(context.Background(), cfg.SimDatabaseURL)
		if err != nil {
			return nil, fmt.Errorf("api: connect simulation database: %w", err)
		}
		if err := simPool.Ping(context.Background()); err != nil {
			simPool.Close()
			return nil, fmt.Errorf("api: ping simulation database: %w", err)
		}
		if _, err := database.Migrate(context.Background(), simPool); err != nil {
			simPool.Close()
			return nil, fmt.Errorf("api: migrate simulation database: %w", err)
		}
		simDB = simPool
	}
	ledgerHandler := &LedgerHandler{}
	poolHandler := NewPoolHandler(engine, collateral.NewGate())
	policyHandler := NewPolicyHandler(engine)
	runtimeHandler := &RuntimeHandler{simDB: simDB, demoMode: cfg.DemoMode}
	liquidityHandler := &LiquidityHandler{}
	collateralHandler := &CollateralHandler{}

	ledgerv1.RegisterLedgerServiceServer(grpcServer, ledgerHandler)
	poolv1.RegisterPoolServiceServer(grpcServer, poolHandler)
	policyv1.RegisterPolicyServiceServer(grpcServer, policyHandler)
	runtimev1.RegisterRuntimeServiceServer(grpcServer, runtimeHandler)
	liquidityv1.RegisterLiquidityServiceServer(grpcServer, liquidityHandler)
	collateralv1.RegisterCollateralServiceServer(grpcServer, collateralHandler)

	return &Server{
		cfg:          cfg,
		db:           db,
		grpcServer:   grpcServer,
		gatewayMux:   gatewayMux,
		healthServer: healthServer,
		simDB:        simDB,
		errorCh:      make(chan error, 2),
	}, nil
}

// GRPCServer exposes the configured gRPC server for service registration.
func (s *Server) GRPCServer() *grpc.Server {
	return s.grpcServer
}

// GatewayMux exposes the gRPC-Gateway mux for route registration.
func (s *Server) GatewayMux() *runtime.ServeMux {
	return s.gatewayMux
}

// Start opens both listeners and starts serving in background goroutines.
func (s *Server) Start() error {
	if s.started {
		return fmt.Errorf("api: server already started")
	}
	grpcListener, err := net.Listen("tcp", s.cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("api: listen grpc: %w", err)
	}
	httpListener, err := net.Listen("tcp", s.cfg.HTTPAddr)
	if err != nil {
		_ = grpcListener.Close()
		return fmt.Errorf("api: listen http: %w", err)
	}
	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", grpcListener.Addr().String())
	}
	gatewayConn, err := grpc.NewClient(
		"passthrough:///tranche",
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		_ = grpcListener.Close()
		_ = httpListener.Close()
		return fmt.Errorf("api: create gateway client: %w", err)
	}
	gatewayCtx := context.Background()
	gatewayRegistrations := []func(context.Context, *runtime.ServeMux, *grpc.ClientConn) error{
		ledgerv1.RegisterLedgerServiceHandler,
		poolv1.RegisterPoolServiceHandler,
		policyv1.RegisterPolicyServiceHandler,
		runtimev1.RegisterRuntimeServiceHandler,
		liquidityv1.RegisterLiquidityServiceHandler,
		collateralv1.RegisterCollateralServiceHandler,
	}
	for _, register := range gatewayRegistrations {
		if err := register(gatewayCtx, s.gatewayMux, gatewayConn); err != nil {
			_ = gatewayConn.Close()
			_ = grpcListener.Close()
			_ = httpListener.Close()
			return fmt.Errorf("api: register gateway service: %w", err)
		}
	}
	s.grpcListener = grpcListener
	s.httpListener = httpListener
	s.gatewayConn = gatewayConn
	s.httpServer = &http.Server{
		Handler:           withCORS(s.cfg.CORSAllowedOrigins, s.gatewayMux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.started = true
	go func() {
		if err := s.grpcServer.Serve(grpcListener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			s.errorCh <- fmt.Errorf("api: grpc serve: %w", err)
		}
	}()
	go func() {
		if err := s.httpServer.Serve(httpListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.errorCh <- fmt.Errorf("api: http serve: %w", err)
		}
	}()
	return nil
}

// Errors reports asynchronous serve errors.
func (s *Server) Errors() <-chan error {
	return s.errorCh
}

// GRPCAddr returns the bound gRPC address, or the configured address before Start.
func (s *Server) GRPCAddr() string {
	if s.grpcListener != nil {
		return s.grpcListener.Addr().String()
	}
	return s.cfg.GRPCAddr
}

// HTTPAddr returns the bound HTTP address, or the configured address before Start.
func (s *Server) HTTPAddr() string {
	if s.httpListener != nil {
		return s.httpListener.Addr().String()
	}
	return s.cfg.HTTPAddr
}

// Serve starts the servers and blocks until ctx is done or a serve error occurs.
func (s *Server) Serve(ctx context.Context) error {
	if err := s.Start(); err != nil {
		return err
	}
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-s.errorCh:
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := s.Shutdown(shutdownCtx)
	if serveErr != nil {
		return serveErr
	}
	return shutdownErr
}

// Shutdown gracefully stops HTTP and gRPC servers, forcing gRPC stop if ctx expires.
func (s *Server) Shutdown(ctx context.Context) error {
	if !s.started {
		if s.simDB != nil {
			s.simDB.Close()
			s.simDB = nil
		}
		return nil
	}
	s.healthServer.Shutdown()
	var firstErr error
	if s.httpServer != nil {
		if err := s.httpServer.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			firstErr = err
		}
	}
	done := make(chan struct{})
	go func() {
		s.grpcServer.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.grpcServer.Stop()
		if firstErr == nil {
			firstErr = ctx.Err()
		}
	}
	if s.gatewayConn != nil {
		if err := s.gatewayConn.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.simDB != nil {
		s.simDB.Close()
		s.simDB = nil
	}
	s.started = false
	return firstErr
}
