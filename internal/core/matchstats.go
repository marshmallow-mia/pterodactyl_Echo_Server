package core

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/match"
)

func (a *App) volume(s Server) string { return filepath.Join(a.Cfg.Panel.WingsData, s.Panel.UUID) }

// Match is a server's current or last match.
func (a *App) Match(s Server) (match.Match, bool) {
	m, err := match.ReadMatch(a.volume(s))
	return m, err == nil
}

// MatchHistory is a server's finished matches, newest first.
func (a *App) MatchHistory(s Server) ([]match.Summary, error) {
	h, err := match.ReadHistory(a.volume(s))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return h.Matches, err
}
