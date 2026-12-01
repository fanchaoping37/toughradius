package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"runtime"
	"strconv"
	"time"
	_ "time/tzdata"

	"github.com/talkincode/toughradius/v9/config"
	"github.com/talkincode/toughradius/v9/internal/accessnet"
	"github.com/talkincode/toughradius/v9/internal/adminapi"
	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/internal/radiusd"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"golang.org/x/sync/errgroup"

	// Import vendor parsers for auto-registration via init()
	"github.com/talkincode/toughradius/v9/internal/radiusd/plugins"
	_ "github.com/talkincode/toughradius/v9/internal/radiusd/plugins/vendorparsers/parsers"
)

var g errgroup.Group

// Build information, injected via ldflags at compile time
// Example: go build -ldflags "-X main.Version=1.0.0 -X main.BuildTime=2024-01-01T00:00:00Z -X main.GitCommit=abc123"
var (
	// Version is the application version injected at build time.
	Version = "develop"
	// BuildTime is the UTC build timestamp injected at build time.
	BuildTime = "unknown"
	// GitCommit is the source commit hash injected at build time.
	GitCommit = "unknown"
)

var (
	h        = flag.Bool("h", false, "help usage")
	showVer  = flag.Bool("v", false, "show version")
	conffile = flag.String("c", "", "config yaml file")
	initdb   = flag.Bool("initdb", false, "run initdb")
	printcfg = flag.Bool("printcfg", false, "print config")
)

func PrintVersion() {
	_, _ = fmt.Fprintf(os.Stdout, "ToughRADIUS %s\n", Version)                         //nolint:errcheck
	_, _ = fmt.Fprintf(os.Stdout, "Build Time: %s\n", BuildTime)                       //nolint:errcheck
	_, _ = fmt.Fprintf(os.Stdout, "Git Commit: %s\n", GitCommit)                       //nolint:errcheck
	_, _ = fmt.Fprintf(os.Stdout, "Go Version: %s\n", runtime.Version())               //nolint:errcheck
	_, _ = fmt.Fprintf(os.Stdout, "OS/Arch:    %s/%s\n", runtime.GOOS, runtime.GOARCH) //nolint:errcheck
}

func printHelp() {
	if *h {
		flag.PrintDefaults()
		os.Exit(0)
	}
}

func main() {
	runtime.GOMAXPROCS(runtime.NumCPU())
	flag.Parse()

	if *showVer {
		PrintVersion()
		os.Exit(0)
	}

	printHelp()

	_config := config.LoadConfig(*conffile)

	if *printcfg {
		fmt.Printf("%+v\n", common.ToJson(_config))
		return
	}

	// Create and initialize application context
	application := app.NewApplication(_config)
	application.Init(_config)

	if *initdb {
		application.InitDb()
		return
	}
	defer application.Release()

	// Resolve managed secrets before any JWT/Portal component captures them.
	vault, err := secretvault.New(application.DB())
	if err != nil {
		log.Fatalf("initialize managed secret vault: %v", err)
	}
	webSecret, err := secretvault.ResolveConfigured(context.Background(), vault,
		application.Config().Web.Secret, domain.SecretTypeWebJWT)
	if err != nil {
		log.Fatalf("resolve web JWT secret: %v", err)
	}
	application.Config().Web.Secret = webSecret

	// Initialize web server and admin API with dependency injection
	g.Go(func() error {
		webserver.Init(application)
		adminapi.Init(application)
		return webserver.Listen(application)
	})

	// Initialize RADIUS service with dependency injection
	radiusService := radiusd.NewRadiusService(application)
	defer radiusService.Release()

	// Inject the credit-control session terminator so scheduled balance checks
	// can disconnect live sessions through RFC 5176 with durable CoA tasks.
	application.SetSessionTerminator(radiusd.NewAccountSessionTerminator(radiusService, application.DB()))

	// Replay durable CoA/DM tasks left in `sending` by a crash. The lease CAS
	// prevents a second instance from replaying the same Disconnect, and the
	// secret resolver re-resolves managed NAS secrets after restart.
	g.Go(func() error {
		manager := radiusd.NewCoATaskManager(application.DB()).
			WithNASSecretResolver(radiusd.NewNASSecretResolver(application.DB()))
		client := radiusd.NewCoAService(radiusService)
		sent, err := manager.RetryPending(context.Background(), client, 50)
		if err != nil {
			log.Printf("startup CoA task replay failed: %v", err)
		} else if sent > 0 {
			log.Printf("startup CoA task replay: %d task(s) retried", sent)
		}
		return nil
	})

	// Drain the durable upstream Accounting-Stop outbox. The resolver loads
	// the upstream by ID and obtains its current secret through the managed vault;
	// no credential is stored in the task row. The application scheduler owns
	// the periodic worker lifecycle instead of a detached infinite goroutine.
	stopManager := radiusd.NewUpstreamStopTaskManager(application.DB()).
		WithSecretResolver(radiusd.NewUpstreamSecretResolver(application.DB()))
	drainUpstreamStops := func() {
		processed, err := stopManager.ProcessPending(context.Background(), 50)
		if err != nil {
			log.Printf("upstream Accounting-Stop outbox worker failed: %v", err)
		} else if processed > 0 {
			log.Printf("upstream Accounting-Stop outbox: %d task(s) processed", processed)
		}
	}
	drainUpstreamStops() // recover tasks immediately during startup
	if scheduler := application.Scheduler(); scheduler != nil {
		if _, err := scheduler.AddFunc("@every 10s", drainUpstreamStops); err != nil {
			log.Printf("register upstream Accounting-Stop outbox worker failed: %v", err)
		}
	}

	// Drain upstream RFC 5176 Disconnect-Request tasks created by PANABIT
	// Stop mode and administrator-initiated session termination. Credentials
	// are resolved from the managed upstream vault on every delivery attempt.
	dmManager := radiusd.NewUpstreamDMTaskManager(application.DB()).
		WithSecretResolver(radiusd.NewUpstreamSecretResolver(application.DB()))
	drainUpstreamDM := func() {
		processed, err := dmManager.ProcessPending(context.Background(), 50)
		if err != nil {
			log.Printf("upstream Disconnect outbox worker failed: %v", err)
		} else if processed > 0 {
			log.Printf("upstream Disconnect outbox: %d task(s) processed", processed)
		}
	}
	drainUpstreamDM()
	if scheduler := application.Scheduler(); scheduler != nil {
		if _, err := scheduler.AddFunc("@every 10s", drainUpstreamDM); err != nil {
			log.Printf("register upstream Disconnect outbox worker failed: %v", err)
		}
	}

	// Replicate mirrors are queued independently for every role=replicate
	// destination. The worker resolves managed secrets at send time and
	// resumes pending tasks after restart.
	replicateManager := radiusd.NewReplicateTaskManager(application.DB()).
		WithSecretResolver(radiusd.NewUpstreamSecretResolver(application.DB()))
	drainReplicates := func() {
		processed, err := replicateManager.ProcessPending(context.Background(), 100)
		if err != nil {
			log.Printf("RADIUS replicate outbox worker failed: %v", err)
		} else if processed > 0 {
			log.Printf("RADIUS replicate outbox: %d task(s) processed", processed)
		}
	}
	drainReplicates()
	if scheduler := application.Scheduler(); scheduler != nil {
		if _, err := scheduler.AddFunc("@every 10s", drainReplicates); err != nil {
			log.Printf("register RADIUS replicate outbox worker failed: %v", err)
		}
	}

	// Initialize plugin system after RadiusService is created
	plugins.InitPlugins(application, radiusService.SessionRepo, radiusService.AccountingRepo)

	// Start RADIUS Auth server
	g.Go(func() error {
		return radiusd.ListenRadiusAuthServer(application, radiusd.NewAuthService(radiusService))
	})

	// Start RADIUS Acct server
	g.Go(func() error {
		return radiusd.ListenRadiusAcctServer(application, radiusd.NewAcctService(radiusService))
	})

	// Start RadSec server
	g.Go(func() error {
		radsec := radiusd.NewRadsecService(
			radiusd.NewAuthService(radiusService),
			radiusd.NewAcctService(radiusService),
		)
		return radiusd.ListenRadsecServer(application, radsec)
	})

	// Start RFC 5176 dynamic-authorization server (upstream CoA/DM relay)
	g.Go(func() error {
		return radiusd.ListenDynAuthServer(application, radiusd.NewDynAuthService(radiusService))
	})

	// Start Huawei/CMCC Portal V2 UDP protocol server (protocol only; the
	// NAS sends RADIUS auth requests to 1812 as usual).
	portalCfg := application.Config().Portal
	if portalCfg.Enabled {
		portalServer := portal.NewServer(portal.ServerConfig{
			BindHost:   portalCfg.BindHost,
			BindPort:   portalCfg.BindPort,
			NASPort:    portalCfg.NASPort,
			Timeout:    time.Duration(portalCfg.Timeout) * time.Second,
			Retries:    portalCfg.Retry,
			SessionTTL: time.Duration(portalCfg.SessionTTL) * time.Second,
		})
		portalSvc := portal.NewService(portalServer)
		portalSvc.Tickets = portal.NewTicketManager(application.Config().Web.Secret, 2*time.Minute)
		portalSvc.RequireTicket = true
		portal.SetActiveService(portalSvc)

		// Load enabled Portal NAS devices from the database before listening.
		var portalNases []domain.PortalNas
		if err := application.DB().Where("status = ?", "enabled").Find(&portalNases).Error; err != nil {
			log.Printf("load portal NAS devices failed: %v", err)
		}
		for _, nas := range portalNases {
			secret, err := secretvault.ResolveConfigured(context.Background(), vault, nas.Secret, domain.SecretTypePortalNAS)
			if err != nil {
				log.Printf("resolve portal NAS %s secret failed: %v", nas.Name, err)
				continue
			}
			if err := portalServer.RegisterNAS(&portal.NAS{
				Addr:   net.JoinHostPort(nas.Addr, strconv.Itoa(nas.Port)),
				Secret: secret,
			}); err != nil {
				log.Printf("register portal NAS %s failed: %v", nas.Name, err)
			}
		}

		g.Go(func() error {
			return portalServer.Listen()
		})
	}

	// Start optional access-network services (DHCP/DNS redirect/DHCPv6).
	// Each service is opt-in via config; disabled services add no listeners.
	accessCfg := application.Config()
	accessSvc, err := accessnet.Start(context.Background(), *accessCfg, func(f func() error) {
		g.Go(f)
	})
	if err != nil {
		log.Printf("accessnet partial configuration error: %v", err)
	}
	defer accessSvc.Stop()

	// Install the captive HTTP 302 redirector into the web server when enabled.
	if accessSvc.Captive != nil {
		webserver.SetCaptiveRedirector(accessSvc.Captive)
		adminapi.SetCaptiveAuthorizer(func(ip net.IP, ttl time.Duration) bool {
			accessSvc.Captive.Authorize(ip, ttl)
			return true
		})
	}

	if err := g.Wait(); err != nil {
		log.Fatal(err)
	}
}
