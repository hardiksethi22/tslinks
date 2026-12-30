package tsnetmgr

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"tailscale.com/tsnet"
)

// TSNetConfig configures real tailscale.com/tsnet nodes.
type TSNetConfig struct {
	DataDir       string
	AuthKey       string
	ClientSecret  string
	AdvertiseTags []string
	ControlURL    string
	EnableTLS     bool
	Logger        *log.Logger
	BuildHandler  HandlerBuilder
}

// TSNetFactory creates isolated tsnet.Server runtimes per namespace.
type TSNetFactory struct {
	cfg TSNetConfig
}

// NewTSNetFactory creates a factory backed by tailscale.com/tsnet.
func NewTSNetFactory(cfg TSNetConfig) *TSNetFactory {
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}
	return &TSNetFactory{cfg: cfg}
}

// NewRuntime instantiates a real tsnet runtime for namespaceSlug.
func (f *TSNetFactory) NewRuntime(namespaceSlug string) (Runtime, error) {
	if f.cfg.BuildHandler == nil {
		return nil, fmt.Errorf("missing HandlerBuilder")
	}
	return &tsnetRuntime{
		slug: namespaceSlug,
		cfg:  f.cfg,
	}, nil
}

type tsnetRuntime struct {
	slug      string
	cfg       TSNetConfig
	mu        sync.Mutex
	server    *tsnet.Server
	httpSrv   *http.Server
	httpsSrv  *http.Server
	listeners []net.Listener
	closed    bool
}

func (rt *tsnetRuntime) Run(ctx context.Context, onStatus StatusCallback) error {
	var statusMu sync.Mutex
	current := Status{
		Slug:      rt.slug,
		State:     StateStarting,
		UpdatedAt: time.Now().UTC(),
	}
	emit := func(st Status) {
		st.Slug = rt.slug
		st.UpdatedAt = time.Now().UTC()
		statusMu.Lock()
		current = st
		statusMu.Unlock()
		onStatus(st)
	}
	emit(current)

	srv := &tsnet.Server{
		Dir:           filepath.Join(rt.cfg.DataDir, "tsnet", rt.slug),
		Hostname:      rt.slug,
		AuthKey:       rt.cfg.AuthKey,
		ClientSecret:  rt.cfg.ClientSecret,
		AdvertiseTags: append([]string(nil), rt.cfg.AdvertiseTags...),
		ControlURL:    rt.cfg.ControlURL,
		UserLogf: func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			rt.cfg.Logger.Printf("[tsnet:%s] %s", rt.slug, msg)
			if authURL := ExtractAuthURL(msg); authURL != "" {
				statusMu.Lock()
				next := current
				next.State = StateNeedsLogin
				next.LoginURL = authURL
				statusMu.Unlock()
				emit(next)
			}
		},
		Logf: func(string, ...any) {},
	}

	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		return nil
	}
	rt.server = srv
	rt.mu.Unlock()

	if err := srv.Start(); err != nil {
		return fmt.Errorf("tsnet start %s: %w", rt.slug, err)
	}

	lc, err := srv.LocalClient()
	if err != nil {
		return fmt.Errorf("tsnet local client %s: %w", rt.slug, err)
	}

	checkStatus := func() {
		stCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		st, err := lc.Status(stCtx)
		if err != nil || st == nil {
			return
		}
		var ips []string
		for _, ip := range st.TailscaleIPs {
			ips = append(ips, ip.String())
		}
		var suffix string
		if st.CurrentTailnet != nil {
			suffix = st.CurrentTailnet.MagicDNSSuffix
		}
		switch st.BackendState {
		case "Running":
			emit(Status{
				Slug:           rt.slug,
				State:          StateRunning,
				IPs:            ips,
				MagicDNSSuffix: suffix,
			})
		case "NeedsLogin", "NeedsMachineAuth":
			statusMu.Lock()
			loginURL := current.LoginURL
			statusMu.Unlock()
			if st.AuthURL != "" {
				loginURL = st.AuthURL
			}
			emit(Status{
				Slug:           rt.slug,
				State:          StateNeedsLogin,
				LoginURL:       loginURL,
				IPs:            ips,
				MagicDNSSuffix: suffix,
			})
		default:
			if st.AuthURL != "" {
				emit(Status{
					Slug:           rt.slug,
					State:          StateNeedsLogin,
					LoginURL:       st.AuthURL,
					IPs:            ips,
					MagicDNSSuffix: suffix,
				})
			}
		}
	}

	// Populate tailnet IPs and MagicDNS suffix before starting HTTP listeners.
	checkStatus()

	handler := rt.cfg.BuildHandler(rt.slug, lc.WhoIs)

	httpLn, err := srv.Listen("tcp", ":80")
	if err != nil {
		return fmt.Errorf("tsnet listen :80 %s: %w", rt.slug, err)
	}

	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	rt.mu.Lock()
	rt.httpSrv = httpSrv
	rt.listeners = append(rt.listeners, httpLn)
	rt.mu.Unlock()

	serveErrCh := make(chan error, 2)
	go func() {
		if err := httpSrv.Serve(httpLn); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			serveErrCh <- fmt.Errorf("http serve %s: %w", rt.slug, err)
		}
	}()

	if rt.cfg.EnableTLS {
		tlsLn, err := srv.ListenTLS("tcp", ":443")
		if err != nil {
			rt.cfg.Logger.Printf("[tsnet:%s] TLS listener unavailable (falling back to :80): %v", rt.slug, err)
		} else {
			httpsSrv := &http.Server{
				Handler:           handler,
				ReadHeaderTimeout: 10 * time.Second,
			}
			rt.mu.Lock()
			rt.httpsSrv = httpsSrv
			rt.listeners = append(rt.listeners, tlsLn)
			rt.mu.Unlock()
			go func() {
				if err := httpsSrv.Serve(tlsLn); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
					serveErrCh <- fmt.Errorf("https serve %s: %w", rt.slug, err)
				}
			}()
		}
	}

	// Poll control status in the background without blocking startup on interactive login.
	pollTicker := time.NewTicker(2 * time.Second)
	defer pollTicker.Stop()
	checkStatus()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-serveErrCh:
			return err
		case <-pollTicker.C:
			checkStatus()
		}
	}
}

func (rt *tsnetRuntime) Close() error {
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		return nil
	}
	rt.closed = true
	httpSrv := rt.httpSrv
	httpsSrv := rt.httpsSrv
	listeners := rt.listeners
	srv := rt.server
	rt.mu.Unlock()

	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if httpSrv != nil {
		_ = httpSrv.Shutdown(shutCtx)
	}
	if httpsSrv != nil {
		_ = httpsSrv.Shutdown(shutCtx)
	}
	for _, ln := range listeners {
		_ = ln.Close()
	}
	if srv != nil {
		return srv.Close()
	}
	return nil
}
