package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"dgxodrive/internal/blob"
	"dgxodrive/internal/httpapi"
	"dgxodrive/internal/store"
	webui "dgxodrive/web"
)

func fatalf(format string, args ...any) {
	slog.Error(fmt.Sprintf(format, args...))
	os.Exit(1)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBoolStrict(key string, fallback bool) bool {
	switch os.Getenv(key) {
	case "":
		return fallback
	case "1":
		return true
	case "0":
		return false
	default:
		fatalf("%s must be 0 or 1", key)
		return fallback
	}
}

func isLoopbackBind(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fatalf("DRIVE_ADDR tidak valid: %v", err)
	}
	if p, err := strconv.Atoi(port); err != nil || p < 0 || p > 65535 {
		fatalf("DRIVE_ADDR port tidak valid: %q", port)
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func purge(st *store.Store, blobs *blob.Store) {
	if err := st.PurgeExpiredSessions(); err != nil {
		slog.Error("purge sessions failed", "error", err.Error())
	}
	if stale, err := st.PurgeStaleUploads(24 * 3600); err != nil {
		slog.Error("purge uploads failed", "error", err.Error())
	} else {
		for _, id := range stale {
			blobs.Discard(id)
		}
	}
	if orphaned, err := st.PurgeTrashOlderThan(30 * 24 * 3600); err != nil {
		slog.Error("purge trash failed", "error", err.Error())
	} else {
		for _, id := range orphaned {
			blobs.Remove(id)
		}
	}
	if orphaned, err := st.PurgeOrphanBlobsOlderThan(24 * 3600); err != nil {
		slog.Error("purge orphan blobs failed", "error", err.Error())
	} else {
		for _, id := range orphaned {
			blobs.Remove(id)
		}
	}
}

func main() {

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "admin", "--help", "-h", "help":
			os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr, os.Stdin, os.Getenv))
		}
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	addr := env("DRIVE_ADDR", "127.0.0.1:8484")
	loopback := isLoopbackBind(addr)

	secureCookies := envBoolStrict("DRIVE_SECURE_COOKIES", true)
	if !loopback && !secureCookies {
		fatalf("DRIVE_SECURE_COOKIES=0 hanya boleh untuk bind loopback")
	}
	trustedProxy := envBoolStrict("DRIVE_TRUSTED_PROXY", false)
	tlsCert := os.Getenv("DRIVE_TLS_CERT")
	tlsKey := os.Getenv("DRIVE_TLS_KEY")
	if (tlsCert == "") != (tlsKey == "") {
		fatalf("DRIVE_TLS_CERT dan DRIVE_TLS_KEY harus diisi berdua")
	}
	if tlsCert != "" && !secureCookies {
		fatalf("DRIVE_SECURE_COOKIES=0 tidak boleh bersama TLS")
	}

	setupToken := os.Getenv("DRIVE_SETUP_TOKEN")
	if setupToken != "" && len(setupToken) < 16 {
		fatalf("DRIVE_SETUP_TOKEN minimal 16 karakter")
	}
	allowLANSetup := envBoolStrict("DRIVE_SETUP_ALLOW_LAN", false)
	if allowLANSetup {
		slog.Warn("setup admin pertama dibuka untuk LAN tanpa kode; matikan DRIVE_SETUP_ALLOW_LAN setelah setup selesai")
	}

	bootstrapDir := env("DRIVE_DATA_DIR", "./data")
	abs, err := filepath.Abs(bootstrapDir)
	if err != nil {
		fatalf("DRIVE_DATA_DIR: %v", err)
	}
	bootstrapDir = abs
	dataDir, err := store.ResolveDataDir(bootstrapDir)
	if err != nil {
		fatalf("data dir pointer: %v", err)
	}

	var maxUpload int64
	if v := os.Getenv("DRIVE_MAX_UPLOAD_MB"); v != "" {
		mb, err := strconv.ParseInt(v, 10, 64)
		if err != nil || mb <= 0 || mb > math.MaxInt64>>20 {
			fatalf("DRIVE_MAX_UPLOAD_MB tidak valid: %q", v)
		}
		maxUpload = mb << 20
	}

	st, err := store.Open(dataDir)
	if err != nil {
		fatalf("open store: %v", err)
	}
	blobs := blob.New(dataDir)
	purge(st, blobs)

	srv := httpapi.New(st, blobs, webui.FS(), httpapi.Config{
		MaxUploadBytes: maxUpload,
		SecureCookies:  secureCookies,
		TrustedProxy:   trustedProxy,
		SetupToken:     setupToken,
		AllowLANSetup:  allowLANSetup,
		BootstrapDir:   bootstrapDir,
		TLSEnabled:     tlsCert != "",
	})

	defer srv.Close()
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:

				if err := srv.RunRetentionCleanup(); err != nil {
					slog.Error("retention cleanup failed", "error", err.Error())
				}
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("DGXO Drive listening", "addr", addr, "dataDir", dataDir,
			"secureCookies", secureCookies, "trustedProxy", trustedProxy)
		if tlsCert != "" {
			errCh <- httpServer.ListenAndServeTLS(tlsCert, tlsKey)
		} else {
			errCh <- httpServer.ListenAndServe()
		}
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatalf("serve: %v", err)
		}
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("graceful shutdown failed", "error", err.Error())
			httpServer.Close()
		}
		<-errCh
	}
}
