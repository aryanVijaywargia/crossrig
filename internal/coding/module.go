package coding

import (
	"context"
	"log/slog"

	"go.uber.org/fx"

	"github.com/aryanvijaywargia/crossrig/internal/agentsetup"
	"github.com/aryanvijaywargia/crossrig/internal/config"
)

// Module provides the sessions of a server and what follows from them, and keeps them up to date.
var Module = fx.Module("coding", fx.Provide(newModuleService), fx.Invoke(func(*Service) {}))

// newModuleService opens the file at once and not in the start hook:
// Fx gives all start hooks 15 s, and a migration of a large file takes longer.
func newModuleService(lc fx.Lifecycle, cfg *config.Config) *Service {
	s := NewService(cfg.DataFile(), LocalHistories()...)
	if places, err := agentsetup.DefaultPlaces(); err != nil {
		slog.Warn("coding_no_setup", "err", err)
	} else {
		s.SetPlaces(&places)
	}
	s.Open(context.Background())
	lc.Append(fx.StartStopHook(s.Start, s.Close))
	return s
}
