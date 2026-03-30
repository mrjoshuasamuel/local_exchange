package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/joshu/local_exchange/internal/auth"
	"github.com/joshu/local_exchange/internal/config"
	"github.com/joshu/local_exchange/internal/files"
	"github.com/joshu/local_exchange/internal/middleware"
	"github.com/joshu/local_exchange/internal/notify"
	"github.com/joshu/local_exchange/internal/snippets"
	"github.com/joshu/local_exchange/internal/tlsutil"
)

type Server struct {
	cfg     *config.Config
	logger  *slog.Logger
	http    *http.Server
	mux     *http.ServeMux
	auth    *auth.Auth
	watcher *notify.Watcher
	hub     *notify.Hub
}

func New(cfg *config.Config, logger *slog.Logger) (*Server, error) {
	mux := http.NewServeMux()
	pskAuth := auth.New(cfg.PSK)

	fileSvc, err := files.NewService(cfg.SharedDir)
	if err != nil {
		return nil, fmt.Errorf("file service: %w", err)
	}
	fileHandler := files.NewHandler(fileSvc, logger, cfg.MaxUploadSize)

	// Snippets
	snippetStore := snippets.NewStore(cfg.SnippetMax, 1<<20) // 1MB max per snippet
	snippetHandler := snippets.NewHandler(snippetStore, logger)

	// File watcher + WebSocket hub
	watcher, err := notify.NewWatcher(cfg.SharedDir, logger)
	if err != nil {
		return nil, fmt.Errorf("file watcher: %w", err)
	}
	hub := notify.NewHub(logger)
	go hub.Run(watcher)

	s := &Server{
		cfg:     cfg,
		logger:  logger,
		mux:     mux,
		auth:    pskAuth,
		watcher: watcher,
		hub:     hub,
	}

	s.registerRoutes(fileHandler, snippetHandler)

	tlsCfg, fingerprint, err := s.buildTLSConfig()
	if err != nil {
		return nil, fmt.Errorf("TLS setup: %w", err)
	}

	rateLimiter := middleware.NewRateLimiter(cfg.RateLimit)
	handler := middleware.Logging(logger)(
		middleware.Security(
			rateLimiter.Middleware(mux),
		),
	)

	s.http = &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      handler,
		TLSConfig:    tlsCfg,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 5 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}

	s.printBanner(fingerprint)

	return s, nil
}

func (s *Server) registerRoutes(fileHandler *files.Handler, snippetHandler *snippets.Handler) {
	// Public routes (no auth)
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /login", s.auth.HandleLogin)
	s.mux.HandleFunc("POST /login", s.auth.HandleLogin)
	s.mux.HandleFunc("GET /logout", s.auth.HandleLogout)

	// Protected routes (auth required)
	s.mux.Handle("/files/", s.auth.Middleware(fileHandler))
	s.mux.Handle("/snippets/", s.auth.Middleware(snippetHandler))
	s.mux.Handle("/ws", s.auth.Middleware(http.HandlerFunc(s.hub.HandleWebSocket)))
	s.mux.Handle("/", s.auth.Middleware(http.HandlerFunc(s.handleRoot)))
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "ok")
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/files/", http.StatusSeeOther)
}

func (s *Server) buildTLSConfig() (*tls.Config, string, error) {
	var cert tls.Certificate
	var err error
	var fingerprint string

	if s.cfg.TLSCert != "" && s.cfg.TLSKey != "" {
		cert, err = tls.LoadX509KeyPair(s.cfg.TLSCert, s.cfg.TLSKey)
		if err != nil {
			return nil, "", fmt.Errorf("load certificate: %w", err)
		}
		s.logger.Info("using provided TLS certificate")
	} else {
		cert, err = tlsutil.GenerateSelfSigned()
		if err != nil {
			return nil, "", fmt.Errorf("generate self-signed cert: %w", err)
		}
		fingerprint = tlsutil.FormatFingerprint(cert)
		s.logger.Info("generated self-signed TLS certificate", "fingerprint", fingerprint)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}, fingerprint, nil
}

func (s *Server) printBanner(fingerprint string) {
	fmt.Println()
	fmt.Println("  Local Exchange")
	fmt.Println("  ──────────────────────────────────")
	fmt.Printf("  Shared folder : %s\n", s.cfg.SharedDir)
	fmt.Printf("  Listening on  : https://0.0.0.0:%d\n", s.cfg.Port)

	if addrs, err := localAddrs(); err == nil {
		for _, addr := range addrs {
			fmt.Printf("  Access URL    : https://%s:%d\n", addr, s.cfg.Port)
		}
	}

	if fingerprint != "" {
		fmt.Printf("  TLS fingerprint: %s\n", fingerprint)
	}
	fmt.Println("  ──────────────────────────────────")
	fmt.Println()
}

func localAddrs() ([]string, error) {
	var addrs []string
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, addr := range ifaces {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
			addrs = append(addrs, ipNet.IP.String())
		}
	}
	return addrs, nil
}

func (s *Server) Start(ctx context.Context) error {
	errCh := make(chan error, 1)

	go func() {
		s.logger.Info("server starting", "port", s.cfg.Port)
		if err := s.http.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("server failed: %w", err)
	case <-ctx.Done():
		s.logger.Info("shutting down server...")
		s.watcher.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.http.Shutdown(shutdownCtx)
	}
}
