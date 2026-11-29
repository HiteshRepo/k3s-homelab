package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	_ "modernc.org/sqlite"
)

func main() {
	cfg := configFromEnv()

	db, err := openDB(cfg.DBPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	store := newStore(db)
	if err := store.migrate(); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	w := newWorker(store, cfg.LiteLLMURL, cfg.LiteLLMKey, cfg.VaultPath)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go w.run(ctx)

	h := newHandler(store, w, cfg.APIKey)
	mux := http.NewServeMux()
	h.register(mux)

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: mux}
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background()) //nolint:errcheck
	}()

	log.Printf("study listening on :%s db=%s", cfg.Port, cfg.DBPath)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("server: %v", err)
		os.Exit(1)
	}
}

type config struct {
	Port       string
	DBPath     string
	LiteLLMURL string
	LiteLLMKey string
	APIKey     string
	VaultPath  string
}

func configFromEnv() config {
	cfg := config{
		Port:       getenv("PORT", "8080"),
		DBPath:     getenv("DB_PATH", "/data/study.db"),
		LiteLLMURL: getenv("LITELLM_URL", "http://litellm.litellm.svc.cluster.local:4000"),
		LiteLLMKey: os.Getenv("LITELLM_API_KEY"),
		APIKey:     os.Getenv("STUDY_API_KEY"),
		VaultPath:  os.Getenv("VAULT_PATH"),
	}
	if cfg.LiteLLMKey == "" {
		log.Println("warning: LITELLM_API_KEY not set — doc generation will fail")
	}
	if cfg.APIKey == "" {
		log.Println("warning: STUDY_API_KEY not set — write endpoints are unprotected")
	}
	return cfg
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
