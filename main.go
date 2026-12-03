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
	"strings"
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

	// Optional strict commercial gate: fail startup when a license is required
	// but missing, tampered, expired or revoked.
	if err := application.EnforceLicenseAtStartup(); err != nil {
		log.Fatalf("license enforcement: %v", err)
	}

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

	// Start Huawei/CMCC Portal V2 UDP protocol server. One UDP socket
	// (portalCfg.BindPort, default 50100) serves both directions, matching
	// mainstream commercial Portal servers; MAC_QUERY (type 48) is handled
	// on that same socket. The NAS still sends RADIUS auth to 1812 itself.
	portalCfg := application.Config().Portal
	if portalCfg.Enabled {
		portalServer := portal.NewServer(portal.ServerConfig{
			BindHost:   portalCfg.BindHost,
			BindPort:   portalCfg.BindPort,
			NASPort:    portalCfg.NASPort,
			Timeout:    time.Duration(portalCfg.Timeout) * time.Second,
			Retries:    portalCfg.Retry,
			SessionTTL: time.Duration(portalCfg.SessionTTL) * time.Second,
			// Type 48 MAC binding lookup uses the same authoritative field
			// (radius_user.mac_addr) as RADIUS MAC/VLAN binding policy. The
			// Type 49 response only reports the binding; the NAS decides whether
			// to send its own Access-Request to UDP 1812.
			OnMacQuery: func(q portal.MacQuery) portal.MacQueryResult {
				if !portalCfg.MacAuthEnabled {
					return portal.MacQueryResult{}
				}
				mac := portal.NormalizeMACAddress(q.MAC)
				if mac == "" {
					return portal.MacQueryResult{}
				}
				compactMAC := strings.ReplaceAll(mac, ":", "")
				var users []domain.RadiusUser
				err := application.DB().
					Where("status = ?", "enabled").
					Where("UPPER(REPLACE(REPLACE(REPLACE(mac_addr, ':', ''), '-', ''), '.', '')) = ?", compactMAC).
					Order("id ASC").Limit(2).Find(&users).Error
				if err != nil || len(users) != 1 {
					return portal.MacQueryResult{}
				}
				return portal.MacQueryResult{Matched: true, Username: users[0].Username}
			},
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
