package config_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/continua-ai/continua/internal/config"
)

func TestLoad_DefaultsHostToLoopback(t *testing.T) {
	t.Setenv("HOST", "")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.NotNil(t, cfg)
	assert.Equal(t, "127.0.0.1", cfg.Server.Host)
}

// The server takes the next free port only when PORT is not set (#467), so Load says
// whether the port is the default.
func TestLoad_Port(t *testing.T) {
	tests := []struct {
		port        string
		wantPort    string
		wantPortSet bool
	}{
		{port: "", wantPort: "8080"},
		{port: "8080", wantPort: "8080", wantPortSet: true},
		{port: "9000", wantPort: "9000", wantPortSet: true},
	}
	for _, tt := range tests {
		t.Run("PORT="+tt.port, func(t *testing.T) {
			t.Setenv("PORT", tt.port)

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, tt.wantPort, cfg.Server.Port)
			assert.Equal(t, tt.wantPortSet, cfg.Server.PortSet)
		})
	}
}

// The data is in the SQLite file $CONTINUA_HOME/coding.db, and the home is ~/.continua by default.
func TestLoad_Home(t *testing.T) {
	userHome := t.TempDir()
	cwd, err := os.Getwd()
	require.NoError(t, err)
	tests := []struct {
		name         string
		continuaHome string
		wantPath     string
	}{
		{name: "default home", wantPath: filepath.Join(userHome, ".continua", "coding.db")},
		{name: "CONTINUA_HOME", continuaHome: "/tmp/x", wantPath: filepath.FromSlash("/tmp/x/coding.db")},
		{name: "relative CONTINUA_HOME", continuaHome: "data", wantPath: filepath.Join(cwd, "data", "coding.db")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", userHome)
			t.Setenv("USERPROFILE", userHome)
			t.Setenv("CONTINUA_HOME", tt.continuaHome)

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, tt.wantPath, cfg.DataFile())
		})
	}
}

func TestLoad_AllowedHosts(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    []string
		wantErr bool
	}{
		{name: "unset", raw: ""},
		{name: "one host", raw: "continua.example.com", want: []string{"continua.example.com"}},
		{name: "list with spaces and empty entries", raw: " a.example , ,b.example:8443,", want: []string{"a.example", "b.example:8443"}},
		{name: "ipv6 literal", raw: "[fd00::5]", want: []string{"[fd00::5]"}},
		{name: "url rejected", raw: "https://continua.example.com", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONTINUA_ALLOWED_HOSTS", tt.raw)

			cfg, err := config.Load()
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, cfg)
				assert.Contains(t, err.Error(), "CONTINUA_ALLOWED_HOSTS")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Server.AllowedHosts)
		})
	}
}

func TestLogLevel(t *testing.T) {
	tests := []struct {
		raw     string
		want    slog.Level
		wantErr bool
	}{
		{raw: "", want: slog.LevelWarn},
		{raw: "debug", want: slog.LevelDebug},
		{raw: "info", want: slog.LevelInfo},
		{raw: "WARN", want: slog.LevelWarn},
		{raw: "error", want: slog.LevelError},
		{raw: "verbose", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", tt.raw)

			level, err := config.LogLevel(slog.LevelWarn)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "LOG_LEVEL")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, level)
		})
	}
}

// A loopback bind is open. Any other bind must set CONTINUA_AUTH_TOKEN, and the
// token then applies on every bind (#282). Only the server checks the bind:
// Load, for commands that serve no requests, accepts every HOST.
func TestLoadServer_AuthToken(t *testing.T) {
	tests := []struct {
		name      string
		host      string
		token     string
		wantToken string
		wantErr   bool
	}{
		{name: "default loopback bind needs no token", host: ""},
		{name: "localhost", host: "localhost"},
		{name: "localhost in upper case", host: "LOCALHOST"},
		{name: "host name that folds to localhost", host: "localho\u017ft", wantErr: true},
		{name: "ipv6 loopback", host: "::1"},
		{name: "any 127/8 address", host: "127.0.0.2"},
		{name: "loopback bind with a token", host: "127.0.0.1", token: "s3cret", wantToken: "s3cret"},
		{name: "wildcard bind with a token", host: "0.0.0.0", token: "  s3cret  ", wantToken: "s3cret"},
		{name: "wildcard bind without a token", host: "0.0.0.0", wantErr: true},
		{name: "ipv6 wildcard bind without a token", host: "::", wantErr: true},
		{name: "LAN address without a token", host: "192.168.1.5", wantErr: true},
		{name: "host name without a token", host: "continua.example", wantErr: true},
		{name: "blank token counts as unset", host: "0.0.0.0", token: "   ", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOST", tt.host)
			t.Setenv("CONTINUA_AUTH_TOKEN", tt.token)

			loaded, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, tt.wantToken, loaded.Server.AuthToken)

			cfg, err := config.LoadServer()
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, cfg)
				assert.Contains(t, err.Error(), "HOST="+tt.host+" is not a loopback address")
				assert.Contains(t, err.Error(), "CONTINUA_AUTH_TOKEN")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantToken, cfg.Server.AuthToken)
		})
	}
}

func TestLoad_AgentsOff(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "1": true} {
		t.Setenv("CONTINUA_AI_DISABLED", value)
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, want, cfg.AgentsOff, value)
	}
	t.Setenv("CONTINUA_AI_DISABLED", "yes please")
	_, err := config.Load()
	require.ErrorContains(t, err, "CONTINUA_AI_DISABLED must be 1 or 0")
}
