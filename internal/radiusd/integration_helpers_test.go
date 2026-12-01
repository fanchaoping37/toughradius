package radiusd

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/talkincode/toughradius/v9/config"
	"github.com/talkincode/toughradius/v9/internal/app"
	"layeh.com/radius"
	"layeh.com/radius/rfc2869"
)

func getFreePort() (int, error) {
	addr, err := net.ResolveUDPAddr("udp", "localhost:0")
	if err != nil {
		return 0, err
	}

	l, err := net.ListenUDP("udp", addr)
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.LocalAddr().(*net.UDPAddr).Port, nil //nolint:errcheck // type assertion is safe for UDP listener
}

func setupTestEnv(t *testing.T) (*app.Application, *config.AppConfig) {
	// Create a temporary directory for the test
	tmpDir, err := os.MkdirTemp("", "toughradius_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(tmpDir) //nolint:errcheck
	})

	// Prepare required workdir sub-directories similar to config.AppConfig.initDirs
	requiredDirs := []string{
		"logs",
		"public",
		"private",
		"backup",
		"data",
		filepath.Join("data", "metrics"),
	}
	for _, dir := range requiredDirs {
		if err := os.MkdirAll(filepath.Join(tmpDir, dir), 0o755); err != nil { //nolint:gosec // G301: test directory
			t.Fatalf("failed to create dir %s: %v", dir, err)
		}
	}

	authPort, err := getFreePort()
	if err != nil {
		t.Fatal(err)
	}
	acctPort, err := getFreePort()
	if err != nil {
		t.Fatal(err)
	}

	cfg := &config.AppConfig{
		System: config.SysConfig{
			Appid:    "ToughRADIUS-Test",
			Location: "Asia/Shanghai",
			Workdir:  tmpDir,
			Debug:    true,
		},
		Database: config.DBConfig{
			Type: "sqlite",
			Name: filepath.Join(tmpDir, "test.db"),
		},
		Radiusd: config.RadiusdConfig{
			Enabled:  true,
			Host:     "127.0.0.1",
			AuthPort: authPort,
			AcctPort: acctPort,
			Debug:    true,
		},
		Logger: config.LogConfig{
			Mode:       "development",
			FileEnable: false,
		},
	}

	application := app.NewApplication(cfg)
	application.Init(cfg)
	// Init already migrated the schema via MigrateDB. Calling InitDb here would
	// DropTable + AutoMigrate every table a second time, which on Windows SQLite
	// costs ~40s per test and made the full EAP integration suite time out.

	return application, cfg
}

func setTestMessageAuthenticator(t *testing.T, packet *radius.Packet, secret string) {
	t.Helper()
	if err := rfc2869.MessageAuthenticator_Set(packet, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	wire, err := packet.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if err := rfc2869.MessageAuthenticator_Set(packet, computeMessageAuthenticator(wire, []byte(secret))); err != nil {
		t.Fatal(err)
	}
}
