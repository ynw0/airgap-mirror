package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"github.com/ynw0/airgap-mirror/internal/logarchive"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	appserver "github.com/ynw0/airgap-mirror/internal/server"
	"github.com/ynw0/airgap-mirror/internal/service"
	storesqlite "github.com/ynw0/airgap-mirror/internal/storage/sqlite"
)

func main() {
	var listen, dbPath, staging, exports, maintenance, token string
	listenDefault := os.Getenv("AIRGAP_MIRROR_LISTEN")
	if listenDefault == "" {
		listenDefault = "127.0.0.1:8787"
	}
	flag.StringVar(&listen, "listen", listenDefault, "HTTP listen address")
	flag.StringVar(&dbPath, "db", "/var/lib/airgap-mirror/server.db", "server SQLite database")
	flag.StringVar(&staging, "staging", "/var/lib/airgap-mirror/transfer-staging", "resumable upload staging directory")
	flag.StringVar(&exports, "exports", "/var/lib/airgap-mirror/state-exports", "State Capsule export directory")
	flag.StringVar(&maintenance, "maintenance", "/var/lib/airgap-mirror/maintenance", "maintenance workspace directory")
	flag.StringVar(&token, "token", os.Getenv("AIRGAP_MIRROR_TOKEN"), "Bearer token; AIRGAP_MIRROR_TOKEN is preferred")
	flag.Parse()
	if token == "" {
		log.Fatal("bearer token is required via -token or AIRGAP_MIRROR_TOKEN")
	}
	for _, p := range []string{filepath.Dir(dbPath), staging, exports, maintenance} {
		if err := os.MkdirAll(p, 0750); err != nil {
			log.Fatal(err)
		}
	}
	absDB, err := filepath.Abs(dbPath)
	if err != nil {
		log.Fatal(err)
	}
	// SQLite PRAGMAs such as busy_timeout and foreign_keys are per connection.
	// Configure every pooled connection, not only the initialization connection.
	dsn := (&url.URL{Scheme: "file", Path: absDB, RawQuery: url.Values{"_pragma": {"busy_timeout(10000)", "foreign_keys(ON)", "synchronous(NORMAL)"}}.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err = storesqlite.InitServer(ctx, db); err != nil {
		cancel()
		log.Fatal(err)
	}
	cancel()
	store := storesqlite.NewServerStore(db)
	registry, err := service.NewDefaultRegistry(http.DefaultClient)
	if err != nil {
		log.Fatal(err)
	}
	publisher := service.PublisherService{Store: store, Catalog: store, Registry: registry}
	importer := service.ImportService{Store: store, Installer: service.FileInstaller{}, Manifest: service.ManifestReader{Open: func(path string) (*sql.DB, error) { return sql.Open("sqlite", path) }}, Publisher: publisher}
	capacity := service.FSCapacityInspector{}

	maintenanceCtx, maintenanceCancel := context.WithCancel(context.Background())
	defer maintenanceCancel()
	maintenanceRunner := service.NewMaintenanceRunner(maintenanceCtx, store, store, store, registry, storesqlite.NewRebuildCatalogFactory(maintenance))
	maintenanceRunner.Candidates = storesqlite.NewGCCandidateFactory(maintenance)
	recoverCtx, recoverCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err = maintenanceRunner.RecoverInterrupted(recoverCtx); err != nil {
		recoverCancel()
		log.Fatal(err)
	}
	if err = importer.SweepCompletedStaging(recoverCtx); err != nil {
		recoverCancel()
		log.Fatal(err)
	}
	if err = store.RecoverExportJobs(recoverCtx); err != nil {
		recoverCancel()
		log.Fatal(err)
	}
	recoverCancel()

	signer := &service.APTSigner{Sources: store, Catalog: store, Jobs: store, GNUPGHOME: os.Getenv("AIRGAP_MIRROR_GNUPGHOME"), KeyID: os.Getenv("AIRGAP_MIRROR_APT_SIGNING_KEY")}
	api := &appserver.API{Store: store, Catalog: store, Registry: registry, Registrar: service.BundleRegistrar{Store: store, Capacity: capacity, StagingRoot: staging}, Transfer: service.TransferService{Store: store}, Importer: importer, Capsules: service.CapsuleService{Store: store, Exporter: store, OutputDir: exports}, Capacity: capacity, BearerToken: token, Signer: signer}
	api.Archive, err = logarchive.Open(maintenanceCtx, db, filepath.Join(filepath.Dir(absDB), "logs", "archive"), true)
	if err != nil {
		log.Fatal(err)
	}
	archiveDone := make(chan struct{})
	go func() { defer close(archiveDone); api.Archive.Run(maintenanceCtx) }()
	api.ExportJobs = &service.ExportJobs{Store: store, Capsules: api.Capsules}
	exportDone := make(chan struct{})
	go func() {
		defer close(exportDone)
		api.ExportJobs.Run(maintenanceCtx)
	}()
	handler := appserver.WithMaintenance(api.Handler(), api, maintenanceRunner, store)
	httpServer := &http.Server{Addr: listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, WriteTimeout: 0}
	errCh := make(chan error, 1)
	go func() { log.Printf("mirror-agent listening on %s", listen); errCh <- httpServer.ListenAndServe() }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case s := <-sig:
		log.Printf("received %s", s)
	case e := <-errCh:
		if e != nil && e != http.ErrServerClosed {
			log.Fatal(e)
		}
	}
	maintenanceCancel()
	<-archiveDone
	shutdown, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if err = httpServer.Shutdown(shutdown); err != nil {
		fmt.Fprintln(os.Stderr, "shutdown:", err)
		_ = httpServer.Close()
	}
	if err = maintenanceRunner.WaitForIdle(shutdown); err != nil {
		log.Printf("maintenance shutdown: %v; unfinished jobs will be recovered on restart", err)
	}
	select {
	case <-exportDone:
	case <-shutdown.Done():
		log.Printf("export shutdown: %v; unfinished exports will be recovered on restart", shutdown.Err())
	}
}
