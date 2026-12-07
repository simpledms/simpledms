package architecture_test

import (
	"go/ast"
	"slices"
	"testing"
)

// Wrapping applications extend the server through PreparedServer and the two menu hooks;
// see docs/adrs/2026.11-saas_extension_seam.md. A new hook is a decision, not a side effect.
func TestPluginRegistryOffersOnlyTheDocumentedHooks(t *testing.T) {
	pkg, found := loadCodebase(t).Package("pluginx")
	if !found {
		t.Fatal("package pluginx not found")
	}

	var interfaces []string
	for _, file := range pkg.SourceFiles() {
		ast.Inspect(file.Syntax, func(node ast.Node) bool {
			spec, isTypeSpec := node.(*ast.TypeSpec)
			if !isTypeSpec {
				return true
			}
			if _, isInterface := spec.Type.(*ast.InterfaceType); isInterface {
				interfaces = append(interfaces, spec.Name.Name)
			}
			return true
		})
	}
	slices.Sort(interfaces)

	want := []string{
		"ExtendMenuItemsHook",
		"ExtendNavigationRailFooterItemsHook",
		"Plugin",
	}
	if !slices.Equal(interfaces, want) {
		t.Fatalf("pluginx declares the interfaces %v, want %v", interfaces, want)
	}
}
