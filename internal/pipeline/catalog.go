package pipeline

import (
	"context"
	"slices"
	"strings"

	"github.com/gucodero/netman/internal/catalog"
)

type CatalogResult struct {
	Root        string
	Pieces      catalog.Catalog
	Diagnostics Diagnostics
}

// BuildCatalog runs the shared analysis without emitting generated files.
func BuildCatalog(ctx context.Context, cfg Config) (*CatalogResult, error) {
	loaded, err := Load(ctx, cfg, true)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if check := ModuleSetupError(err, func() bool {
		return loaded != nil && slices.ContainsFunc(loaded.Diagnostics, func(d Diagnostic) bool {
			return d.IsError() && strings.Contains(d.Message, MissingSum)
		})
	}); check != nil {
		return nil, check
	}
	if err != nil {
		return nil, err
	}
	result := &CatalogResult{Diagnostics: loaded.Diagnostics}
	if loaded.Program != nil {
		result.Root, result.Pieces = loaded.Program.ModuleDir, loaded.Program.Catalog
	}
	return result, nil
}
