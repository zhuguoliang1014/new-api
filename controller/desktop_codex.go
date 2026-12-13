package controller

import (
	_ "embed"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// Only these descriptive fields can cross the desktop configuration boundary.
// Keys, commands, agent instructions, endpoints and paths are never catalog fields.
type desktopCodexSpec struct {
	Label     string   `json:"label,omitempty"`
	Levels    []string `json:"levels"`
	Preferred string   `json:"preferred,omitempty"`
	Context   int      `json:"context,omitempty"`
	Images    bool     `json:"images"`
}

//go:embed resources/desktop-codex.json
var desktopCodexDefaults []byte

func desktopCodexSpecs() (map[string]desktopCodexSpec, error) {
	var specs map[string]desktopCodexSpec
	if err := common.Unmarshal(desktopCodexDefaults, &specs); err != nil {
		return nil, err
	}
	// An optional operator-owned file is reloaded per Codex sync. The file is
	// a map of complete per-model overrides, never a list of entitlements.
	if path := os.Getenv("AIPROXY_CODEX_MODELS_FILE"); path != "" {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		const maxSize = 512 << 10
		data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
		if err != nil || len(data) > maxSize {
			return nil, errors.New("invalid catalog size")
		}
		var overrides map[string]desktopCodexSpec
		if common.Unmarshal(data, &overrides) != nil || overrides == nil {
			return nil, errors.New("invalid catalog overrides")
		}
		maps.Copy(specs, overrides)
	}
	for id, spec := range specs {
		badLabel := len(spec.Label) > 120 || strings.IndexFunc(spec.Label, unicode.IsControl) >= 0
		badWindow := spec.Context != 0 && (spec.Context < 1024 || spec.Context > 16_000_000)
		badPreferred := (len(spec.Levels) == 0 && spec.Preferred != "") ||
			(len(spec.Levels) > 0 && !slices.Contains(spec.Levels, spec.Preferred))
		if id == "" || len(id) > 160 || badLabel || badWindow || spec.Levels == nil || badPreferred {
			return nil, errors.New("invalid model metadata")
		}
		for i, level := range spec.Levels {
			switch level {
			case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent":
			default:
				return nil, errors.New("unknown effort")
			}
			if slices.Contains(spec.Levels[:i], level) {
				return nil, errors.New("duplicate effort")
			}
		}
	}
	return specs, nil
}

func listDesktopCodexModels(c *gin.Context, routes []model.DesktopRoute) {
	specs, err := desktopCodexSpecs()
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "CODEX_CATALOG_UNAVAILABLE"})
		return
	}
	type entry struct {
		ID        string                  `json:"id"`
		Protocols []constant.EndpointType `json:"supported_endpoint_types"`
		Codex     desktopCodexSpec        `json:"codex"`
	}
	items := make([]entry, 0, len(routes))
	for _, route := range routes {
		if !slices.Contains(route.Protocols, constant.EndpointTypeOpenAIResponse) {
			continue
		}
		spec, known := specs[route.Model]
		if !known {
			spec.Levels = []string{}
		}
		items = append(items, entry{ID: route.Model, Protocols: []constant.EndpointType{constant.EndpointTypeOpenAIResponse}, Codex: spec})
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "codex_version": 1, "data": items})
}
