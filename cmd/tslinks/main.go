package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/brand"
	"github.com/hardiksethi22/tslinks/internal/config"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/obs"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
	"github.com/hardiksethi22/tslinks/internal/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "backup":
			os.Exit(runBackup(os.Args[2:]))
		case "restore":
			os.Exit(runRestore(os.Args[2:]))
		}
	}

	var (
		configPath  string
		listenDev   string
		showVersion bool
	)
	flag.StringVar(&configPath, "config", "", "optional path to YAML configuration file")
	flag.StringVar(&listenDev, "listen-dev", "", "local loopback listen address for dev/preview without tsnet (never for production)")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.Parse()

	if showVersion {
		fmt.Printf("%s %s\n", brand.BinaryName, brand.Version)
		return
	}

	slogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(slogger)
	logger := slog.NewLogLogger(slogger.Handler(), slog.LevelInfo)
	cfg, err := config.Load(configPath, listenDev)
	if err != nil {
		logger.Fatalf("config error: %v", err)
	}

	dbPath := filepath.Join(cfg.DataDir, "tslinks.db")
	st, err := store.Open(dbPath)
	if err != nil {
		logger.Fatalf("store error: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Printf("store close error: %v", err)
		}
	}()

	for _, nsSlug := range cfg.Namespaces {
		if _, err := st.EnsureNamespace(context.Background(), nsSlug, cfg.AdminLogin); err != nil {
			logger.Fatalf("bootstrap namespace %q: %v", nsSlug, err)
		}
	}

	existing, err := st.ListNamespaces(context.Background())
	if err != nil {
		logger.Fatalf("list namespaces: %v", err)
	}
	if len(existing) == 0 && cfg.ListenDev != "" {
		ns, err := st.EnsureNamespace(context.Background(), "dev", "dev@localhost")
		if err != nil {
			logger.Fatalf("create dev namespace: %v", err)
		}
		existing = []store.Namespace{ns}
	}
	if len(existing) == 0 {
		logger.Fatalf("no namespaces configured; set TSLINKS_NAMESPACES (e.g. homelab,personal)")
	}

	checker := health.NewChecker(nil, cfg.HealthInterval, 3*time.Second)
	metrics := obs.NewMetrics()
	clicks := store.NewClickWriter(st, store.ClickWriterOptions{Logger: logger})
	clicks.Start()
	queueStats := func() obs.QueueStats {
		return obs.QueueStats{
			Depth:       clicks.QueueDepth(),
			Dropped:     clicks.Dropped(),
			Flushed:     clicks.Flushed(),
			WriteErrors: clicks.WriteErrors(),
		}
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		handlersMu sync.Mutex
		handlers   []*web.Handler
		healthWG   sync.WaitGroup
	)
	trackHandler := func(h *web.Handler) {
		handlersMu.Lock()
		handlers = append(handlers, h)
		handlersMu.Unlock()
	}
	waitHandlers := func() {
		handlersMu.Lock()
		snapshot := append([]*web.Handler(nil), handlers...)
		handlersMu.Unlock()
		for _, h := range snapshot {
			h.Wait()
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := clicks.Close(shutCtx); err != nil {
			logger.Printf("click writer shutdown error: %v", err)
		}
		healthWG.Wait()
	}

	if cfg.HealthInterval > 0 {
		healthWG.Add(1)
		go func() {
			defer healthWG.Done()
			runHealthLoop(rootCtx, st, checker, cfg.HealthInterval)
		}()
	}

	if cfg.ListenDev != "" {
		nsSlug := existing[0].Slug
		h := web.NewHandler(nsSlug, web.Deps{
			Store:  st,
			Clicks: clicks,
			Resolver: auth.StaticResolver{
				Identity: auth.Identity{
					Login:       "dev@localhost",
					DisplayName: "Local Dev",
					NodeName:    "localhost",
					IsAdmin:     true,
				},
			},
			Health:           checker,
			Metrics:          metrics,
			QueueStats:       queueStats,
			DataDir:          cfg.DataDir,
			ExtraHosts:       cfg.ExtraHosts,
			CanCreateDynamic: true,
			DevMode:          true,
			Logger:           logger,
			Slog:             slogger,
		})
		trackHandler(h)

		srv := &http.Server{
			Addr:              cfg.ListenDev,
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			<-rootCtx.Done()
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
		}()

		logger.Printf("%s dev preview listening on http://%s (namespace=%s, NO tsnet auth)", brand.DisplayName, cfg.ListenDev, nsSlug)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("dev server failed: %v", err)
		}
		waitHandlers()
		return
	}

	var mgr *tsnetmgr.Registry
	if adminLogin, err := auth.ResolveAdminLogin(context.Background(), cfg.AdminLogin, st); err != nil {
		logger.Printf("WARNING: could not read stored admin login: %v", err)
	} else if adminLogin == "" {
		logger.Printf("WARNING: %s", auth.NoAdminSetupMessage)
	}
	factory := tsnetmgr.NewTSNetFactory(tsnetmgr.TSNetConfig{
		DataDir:       cfg.DataDir,
		AuthKey:       cfg.AuthKey,
		ClientSecret:  cfg.ClientSecret,
		AdvertiseTags: cfg.AdvertiseTags,
		ControlURL:    cfg.ControlURL,
		EnableTLS:     cfg.EnableTLS,
		Logger:        logger,
		BuildHandler: func(nsSlug string, whois tsnetmgr.WhoIsFunc) http.Handler {
			resolver := &auth.TailscaleResolver{
				WhoIs:           auth.WhoIsFunc(whois),
				ConfiguredAdmin: cfg.AdminLogin,
				Settings:        st,
				LocalTailnetSuffix: func() string {
					if mgr == nil {
						return ""
					}
					return mgr.Status(nsSlug).MagicDNSSuffix
				},
				Logger: logger,
			}
			h := web.NewHandler(nsSlug, web.Deps{
				Store:            st,
				Clicks:           clicks,
				Manager:          mgr,
				Resolver:         resolver,
				Health:           checker,
				Metrics:          metrics,
				QueueStats:       queueStats,
				DataDir:          cfg.DataDir,
				ExtraHosts:       cfg.ExtraHosts,
				CanCreateDynamic: cfg.SupportsDynamicNamespaces(),
				Logger:           logger,
				Slog:             slogger,
			})
			trackHandler(h)
			return h
		},
	})
	mgr = tsnetmgr.NewRegistry(factory)

	for _, ns := range existing {
		if err := mgr.StartNamespace(rootCtx, ns.Slug); err != nil {
			logger.Printf("failed to start namespace %q: %v", ns.Slug, err)
		}
	}

	logger.Printf("%s %s started %d namespace(s)", brand.DisplayName, brand.Version, len(existing))
	<-rootCtx.Done()
	logger.Printf("shutting down %s...", brand.DisplayName)
	if err := mgr.CloseAll(); err != nil {
		logger.Printf("shutdown error: %v", err)
	}
	waitHandlers()
}

func runHealthLoop(ctx context.Context, st *store.Store, checker *health.Checker, interval time.Duration) {
	run := func() {
		namespaces, err := st.ListNamespaces(ctx)
		if err != nil {
			return
		}
		active := make(map[string]struct{})
		for _, ns := range namespaces {
			if !ns.ShowHealthDots {
				continue
			}
			links, err := st.ListLinks(ctx, ns.ID)
			if err != nil {
				continue
			}
			for _, l := range links {
				if ctx.Err() != nil {
					return
				}
				active[l.TargetURL] = struct{}{}
				checker.Check(ctx, l.TargetURL)
			}
		}
		checker.Prune(active)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
