package server

import (
	"net/http"
	"sort"
	"strings"

	"github.com/mixtusmax/norn-api/internal/catalog"
	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
)

type plazaModelItem struct {
	domain.ModelPricing
	Routed            bool     `json:"routed"`
	AvailableChannels int      `json:"available_channels"`
	Groups            []string `json:"groups"`
}

type plazaVendorSummary struct {
	Name        string `json:"name"`
	ModelCount  int    `json:"model_count"`
	RoutedCount int    `json:"routed_count"`
}

type plazaGroupMultiplier struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	Multiplier float64 `json:"multiplier"`
}

// handlePublicPlaza serves GET /api/v1/plaza (public, read-only) powering the Model Plaza
// with published models, live healthy channel availability counts (zero secrets leaked),
// vendor summaries, group pricing multipliers, and the full curated upstream provider catalog.
func (s *Server) handlePublicPlaza(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	models, err := s.store.ListModels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load model catalog")
		return
	}
	channels, _ := s.store.ListChannels(r.Context())
	ws, _ := s.store.GetSettings(r.Context())

	healthyChannels := make([]domain.Channel, 0, len(channels))
	for _, ch := range channels {
		if ch.Status == domain.ChannelHealthy {
			healthyChannels = append(healthyChannels, ch)
		}
	}

	items := make([]plazaModelItem, 0, len(models))
	vendorMap := make(map[string]*plazaVendorSummary)
	routedTotal := 0

	for _, m := range models {
		matchedChs := 0
		groupSet := make(map[string]struct{})
		for _, ch := range healthyChannels {
			if security.MatchPattern(ch.Models, m.ID) {
				matchedChs++
				for _, g := range ch.Groups {
					g = strings.TrimSpace(g)
					if g != "" {
						groupSet[g] = struct{}{}
					}
				}
			}
		}
		groups := make([]string, 0, len(groupSet))
		for g := range groupSet {
			groups = append(groups, g)
		}
		sort.Strings(groups)
		routed := matchedChs > 0
		if routed {
			routedTotal++
		}
		items = append(items, plazaModelItem{
			ModelPricing:      m,
			Routed:            routed,
			AvailableChannels: matchedChs,
			Groups:            groups,
		})

		vs := vendorMap[m.Provider]
		if vs == nil {
			vs = &plazaVendorSummary{Name: m.Provider}
			vendorMap[m.Provider] = vs
		}
		vs.ModelCount++
		if routed {
			vs.RoutedCount++
		}
	}

	vendors := make([]plazaVendorSummary, 0, len(vendorMap))
	for _, v := range vendorMap {
		vendors = append(vendors, *v)
	}
	sort.Slice(vendors, func(i, j int) bool {
		if vendors[i].ModelCount != vendors[j].ModelCount {
			return vendors[i].ModelCount > vendors[j].ModelCount
		}
		return vendors[i].Name < vendors[j].Name
	})

	origin := ws.PublicOrigin
	if origin == "" {
		origin = s.cfg.PublicOrigin
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"models":       items,
		"vendors":      vendors,
		"routed_total": routedTotal,
		"groups": []plazaGroupMultiplier{
			{ID: "default", Label: "Standard (1.0×)", Multiplier: 1.0},
			{ID: "enterprise", Label: "Enterprise (0.85×)", Multiplier: 0.85},
		},
		"providers":     catalog.AllProviders(),
		"categories":    catalog.Categories(),
		"public_origin": origin,
	})
}

// handleProvidersCatalog serves GET /api/v1/providers returning all curated upstream provider presets.
func (s *Server) handleProvidersCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      catalog.AllProviders(),
		"categories": catalog.Categories(),
	})
}
