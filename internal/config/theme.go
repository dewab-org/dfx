package config

import (
	"fmt"
	"strings"

	"github.com/dewab-org/dfx/internal/render"
)

// Default capacity thresholds, used when a config theme does not set its own.
// They match the shipped palettes so a theme that only names colours behaves
// the way the built-ins do.
const (
	defaultMidAt  = 0.75
	defaultHighAt = 0.90
)

// RenderThemes converts the config's theme tables into renderer themes, keyed
// by lower-cased name so lookup is case-insensitive.
//
// Validate has already checked every colour spec, so a failure here means the
// config was not validated and is worth surfacing rather than ignoring.
func (c Config) RenderThemes() (map[string]render.Theme, error) {
	if len(c.Themes) == 0 {
		return nil, nil
	}

	out := make(map[string]render.Theme, len(c.Themes))
	for name, t := range c.Themes {
		rt := render.Theme{
			Name:   name,
			MidAt:  defaultMidAt,
			HighAt: defaultHighAt,
		}

		for _, f := range []struct {
			role string
			spec ColorSpec
			dst  *string
		}{
			{"header", t.Header, &rt.HeaderColor},
			{"dim", t.Dim, &rt.DimColor},
			{"track", t.Track, &rt.TrackColor},
			{"low", t.Low, &rt.LowColor},
			{"mid", t.Mid, &rt.MidColor},
			{"high", t.High, &rt.HighColor},
		} {
			code, err := f.spec.Parse()
			if err != nil {
				return nil, fmt.Errorf("theme.%s.%s: %w", name, f.role, err)
			}
			*f.dst = code
		}

		if t.MidAt != nil {
			rt.MidAt = *t.MidAt
		}
		if t.HighAt != nil {
			rt.HighAt = *t.HighAt
		}

		out[strings.ToLower(name)] = rt
	}
	return out, nil
}
