// Command server runs the voice-to-CRM backend.
package main

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"voice-to-crm/internal/aigateway"
	"voice-to-crm/internal/api"
	"voice-to-crm/internal/integration"
	"voice-to-crm/internal/memo"
	"voice-to-crm/internal/queue"
	"voice-to-crm/internal/worker"
)

const workerCount = 3

type config struct {
	host, port, dataDir, openAIKey, hubSpotKey string
}

// loadConfig reads the environment. Empty variables count as unset, so an
// empty HOST does not open the server to the whole network.
func loadConfig() (config, error) {
	cfg := config{
		host:    cmp.Or(os.Getenv("HOST"), "127.0.0.1"),
		port:    cmp.Or(os.Getenv("PORT"), "8080"),
		dataDir: cmp.Or(os.Getenv("DATA_DIR"), "data"),
	}
	var err error
	if cfg.openAIKey, err = requiredKey("OPENAI_API_KEY"); err != nil {
		return config{}, err
	}
	if cfg.hubSpotKey, err = requiredKey("HUBSPOT_SERVICE_KEY"); err != nil {
		return config{}, err
	}
	return cfg, nil
}

func requiredKey(name string) (string, error) {
	key := strings.TrimSpace(os.Getenv(name))
	if key == "" {
		return "", fmt.Errorf("%s is missing or empty: set it in .env or in the environment", name)
	}
	return key, nil
}

func main() {
	if err := loadEnv(".env"); err != nil {
		log.Fatal(err)
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	store, err := memo.NewStore(cfg.dataDir)
	if err != nil {
		log.Fatal(err)
	}

	// Two programs on the same memos would write to the CRM twice.
	lock, err := memo.LockDir(cfg.dataDir)
	if err != nil {
		log.Fatal(err)
	}

	// A program that cannot serve must not start working on the memos.
	listener, err := net.Listen("tcp", net.JoinHostPort(cfg.host, cfg.port))
	if err != nil {
		log.Fatal(err)
	}

	gin.SetMode(gin.ReleaseMode)
	hubSpot := integration.New(cfg.hubSpotKey)
	ai := aigateway.New(cfg.openAIKey, hubSpot)
	handler, err := start(context.Background(), store, ai, hubSpot, cfg.host)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // enough for a full upload on a slow line
	}
	log.Printf("listening on http://%s, data directory %q", listener.Addr(), cfg.dataDir)
	err = server.Serve(listener)
	runtime.KeepAlive(lock) // holds the lock until here
	log.Fatal(err)
}

// start continues the memos of the last run, starts the workers and returns the
// HTTP handler. No request is served before the old memos are queued, so no
// memo is queued twice. host is the configured HOST.
func start(ctx context.Context, store *memo.Store, ai worker.AI, crm worker.CRM, host string) (http.Handler, error) {
	q := queue.New()
	if err := worker.Recover(store, q); err != nil {
		return nil, err
	}
	w := worker.New(store, ai, crm)
	for range workerCount {
		go w.Run(ctx, q.IDs())
	}
	return api.New(store, q, host), nil
}
