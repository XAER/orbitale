package main

import (
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

// Every registered integration needs a category for the wizard's filters.
func TestCatalogCategories(t *testing.T) {
	known := map[integrations.Category]bool{
		integrations.CategoryVirtualization: true, integrations.CategoryStorage: true, integrations.CategoryNetwork: true,
		integrations.CategoryMonitoring: true, integrations.CategoryMedia: true, integrations.CategoryHome: true,
	}
	defs := integrations.Definitions()
	if len(defs) < 20 {
		t.Fatalf("only %d integrations registered", len(defs))
	}
	for _, d := range defs {
		if !known[d.Category] {
			t.Errorf("%s has category %q", d.Type, d.Category)
		}
	}
}
