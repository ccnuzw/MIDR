package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"midr/backend/internal/api"
	"midr/backend/internal/cache"
	agentclient "midr/backend/internal/integrations/agent"
	"midr/backend/internal/integrations/llm"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
	"midr/backend/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	pool, err := repository.OpenPostgres(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	migrationContext, cancelMigration := context.WithTimeout(ctx, 30*time.Second)
	err = migrations.Apply(migrationContext, pool)
	cancelMigration()
	if err != nil {
		return errors.New("could not apply PostgreSQL migrations")
	}

	checks := map[string]api.Check{"postgres": pool.PingContext}
	var loginLimiter service.LoginLimiter
	if redisURL := os.Getenv("REDIS_URL"); redisURL != "" {
		options, err := redis.ParseURL(redisURL)
		if err != nil {
			return errors.New("invalid Redis configuration")
		}
		redisClient := redis.NewClient(options)
		defer redisClient.Close()
		checks["redis"] = func(ctx context.Context) error { return redisClient.Ping(ctx).Err() }
		loginLimiter = cache.LoginLimiter{Client: redisClient}
	}
	if agentURL := os.Getenv("AGENT_URL"); agentURL != "" {
		checks["agent"] = api.HTTPHealth(agentURL)
	}

	address := os.Getenv("API_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	publicOrigin := os.Getenv("MIDR_PUBLIC_ORIGIN")
	if publicOrigin != "" && !api.ValidPublicOrigin(publicOrigin) {
		return errors.New("MIDR_PUBLIC_ORIGIN must be an HTTPS origin or a loopback HTTP origin")
	}
	identity := repository.NewIdentity(pool)
	accounts, err := service.NewAccountService(identity, loginLimiter)
	if err != nil {
		return err
	}
	platform := &api.Platform{Accounts: accounts, Members: &service.MemberService{Store: identity}, PublicOrigin: publicOrigin, TrustProxy: os.Getenv("MIDR_TRUST_REVERSE_PROXY") == "1"}
	endpoints, err := referenceConfig("MIDR_PROVIDER_ENDPOINTS")
	if err != nil {
		return err
	}
	credentials, err := referenceConfig("MIDR_PROVIDER_CREDENTIALS")
	if err != nil {
		return err
	}
	adapters, err := llm.New(endpoints, credentials)
	if err != nil {
		return errors.New("invalid provider endpoint mapping")
	}
	platform.Models = &service.ModelService{Store: identity, Adapters: adapters}
	mediaOrigins, err := referenceConfig("MIDR_MEDIA_RESULT_ORIGINS")
	if err != nil {
		return err
	}
	if err := adapters.ConfigureMediaOrigins(mediaOrigins); err != nil {
		return errors.New("invalid media result origin mapping")
	}
	vertexOutput, err := referenceConfig("MIDR_VERTEX_OUTPUT_URIS")
	if err != nil {
		return err
	}
	if err := adapters.ConfigureVertexOutput(vertexOutput); err != nil {
		return errors.New("invalid Vertex output mapping")
	}
	if os.Getenv("MIDR_MEDIA_ENABLED") != "0" {
		platform.Media = &service.MediaService{Models: platform.Models, Store: identity, Generator: adapters}
		if os.Getenv("MIDR_MEDIA_TASKS_ENABLED") != "0" {
			platform.MediaTasks = &service.MediaTaskService{Models: platform.Models, Store: identity, Adapter: adapters}
			go platform.MediaTasks.RunWorker(ctx)
		}
	}
	go purgeMedia(ctx, identity)
	goToAgent, agentToGo := os.Getenv("MIDR_GO_TO_AGENT_TOKEN"), os.Getenv("MIDR_AGENT_TO_GO_TOKEN")
	if (goToAgent != "" || agentToGo != "") && (len(goToAgent) < 32 || len(agentToGo) < 32 || goToAgent == agentToGo) {
		return errors.New("configure two distinct Agent credentials of at least 32 characters")
	}
	platform.Agent = &api.AgentPlatform{Client: agentclient.Client{URL: os.Getenv("AGENT_URL"), Token: goToAgent}, InboundToken: agentToGo, Checks: checks}
	server := &http.Server{
		Addr:              address,
		Handler:           api.NewPlatformRouter(checks, platform),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
	}
	serverError := make(chan error, 1)
	go func() { serverError <- server.ListenAndServe() }()
	slog.Info("API starting", "address", address)
	select {
	case err := <-serverError:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func purgeMedia(ctx context.Context, identity *repository.Identity) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := identity.PurgeExpiredMedia(cleanup)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("could not purge expired media")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func referenceConfig(name string) (map[string]string, error) {
	result := map[string]string{}
	if raw := os.Getenv(name); raw != "" && json.Unmarshal([]byte(raw), &result) != nil {
		return nil, errors.New(name + " must be a JSON object mapping references to strings")
	}
	return result, nil
}
