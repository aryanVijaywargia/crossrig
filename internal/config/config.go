package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultPort is the server's port when PORT is not set.
const DefaultPort = 8080

// Config holds the application configuration, loaded from environment variables only.
type Config struct {
	Server ServerConfig
	// Home is the folder of the data: CROSSRIG_HOME, or ~/.crossrig.
	Home string
	// AgentsOff is CROSSRIG_AI_DISABLED: Crossrig starts no agent, and gives none an answer over MCP.
	AgentsOff bool
}

// DataFile is the SQLite file with what Crossrig read of the session histories and what the user
// decided (internal/coding).
func (c *Config) DataFile() string {
	return filepath.Join(c.Home, "coding.db")
}

// KeysFile holds the API keys that the user gave to Crossrig on a computer without an OS keychain,
// and else the names of those in the keychain.
func (c *Config) KeysFile() string {
	return filepath.Join(c.Home, "credentials.json")
}

// ServerConfig holds HTTP server configuration.
type ServerConfig struct {
	Host string
	Port string
	// PortSet reports that PORT was set. On DefaultPort the server takes the next free
	// port when DefaultPort is in use; on a port that PORT names it fails instead.
	PortSet bool
	// AllowedHosts are the host names, beyond loopback and Host, that requests may
	// address in their Host or Origin header. Sourced from CROSSRIG_ALLOWED_HOSTS,
	// a comma-separated list.
	AllowedHosts []string
	// AuthToken is the bearer token every request must send, from
	// CROSSRIG_AUTH_TOKEN. Empty means no request needs a credential, which Load
	// allows only on a loopback bind.
	AuthToken string
}

// Address returns the server address in host:port format.
func (s *ServerConfig) Address() string {
	return s.Host + ":" + s.Port
}

// LogLevel reads LOG_LEVEL: debug, info, warn or error. An unset LOG_LEVEL gives
// fallback. serve applies it before Fx starts, so LOG_LEVEL=debug also shows the Fx
// events.
func LogLevel(fallback slog.Level) (slog.Level, error) {
	level := fallback
	value := strings.TrimSpace(os.Getenv("LOG_LEVEL"))
	if value == "" {
		return level, nil
	}
	if err := level.UnmarshalText([]byte(value)); err != nil {
		return 0, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error: %w", err)
	}
	return level, nil
}

// Load loads configuration from environment variables, all optional: CROSSRIG_HOME (default
// ~/.crossrig), HOST (default 127.0.0.1), PORT (default 8080), CROSSRIG_ALLOWED_HOSTS,
// CROSSRIG_AUTH_TOKEN and CROSSRIG_AI_DISABLED.
//
// Load does not check the bind, so commands that serve no requests, such as demo, run with any
// HOST. The server loads with LoadServer.
func Load() (*Config, error) {
	home, err := crossrigHome()
	if err != nil {
		return nil, err
	}

	host := os.Getenv("HOST")
	if host == "" {
		host = "127.0.0.1"
	}

	port := os.Getenv("PORT")
	portSet := port != ""
	if !portSet {
		port = strconv.Itoa(DefaultPort)
	}

	allowedHosts, err := loadAllowedHosts()
	if err != nil {
		return nil, err
	}

	agentsOff, err := loadBool("CROSSRIG_AI_DISABLED")
	if err != nil {
		return nil, err
	}

	return &Config{
		Server: ServerConfig{
			Host:         host,
			Port:         port,
			PortSet:      portSet,
			AllowedHosts: allowedHosts,
			AuthToken:    strings.TrimSpace(os.Getenv("CROSSRIG_AUTH_TOKEN")),
		},
		Home:      home,
		AgentsOff: agentsOff,
	}, nil
}

// crossrigHome returns CROSSRIG_HOME as an absolute path, or ~/.crossrig when it is
// not set.
func crossrigHome() (string, error) {
	if home := os.Getenv("CROSSRIG_HOME"); home != "" {
		abs, err := filepath.Abs(home)
		if err != nil {
			return "", fmt.Errorf("CROSSRIG_HOME: %w", err)
		}
		return abs, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("set CROSSRIG_HOME: %w", err)
	}
	return filepath.Join(userHome, ".crossrig"), nil
}

// LoadServer loads the configuration of the process that serves requests. A server
// reachable from other machines must not be open, so a HOST that is not a loopback
// address needs CROSSRIG_AUTH_TOKEN, and every request must then carry the token.
func LoadServer() (*Config, error) {
	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	if cfg.Server.AuthToken == "" && !IsLoopbackHost(cfg.Server.Host) {
		return nil, fmt.Errorf("HOST=%s is not a loopback address: set CROSSRIG_AUTH_TOKEN to require "+
			"`Authorization: Bearer <token>` on every request, or bind HOST=127.0.0.1", cfg.Server.Host)
	}
	return cfg, nil
}

// IsLoopbackHost reports whether a host names only the loopback interface: localhost
// or a loopback address. A wildcard address or any other host name is not loopback. The
// length check leaves out localhoſt, which strings.EqualFold takes for localhost.
func IsLoopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if len(host) == len("localhost") && strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loadAllowedHosts reads CROSSRIG_ALLOWED_HOSTS. An entry is a host name, with
// an optional port; a URL is rejected because its scheme would never match.
func loadAllowedHosts() ([]string, error) {
	var hosts []string
	for _, entry := range strings.Split(os.Getenv("CROSSRIG_ALLOWED_HOSTS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			return nil, fmt.Errorf("CROSSRIG_ALLOWED_HOSTS entries must be host names, not URLs: %q", entry)
		}
		hosts = append(hosts, entry)
	}
	return hosts, nil
}

func loadBool(key string) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return false, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be 1 or 0: %w", key, err)
	}
	return value, nil
}
