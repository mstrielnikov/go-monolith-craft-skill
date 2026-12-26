package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoUnsafeMapBagAnalyzer = &analysis.Analyzer{
	Name:     "no_unsafe_map_bag",
	Doc:      "rejects untyped dictionary bags such as map[string]any, map[string]interface{}, and map[any]V",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoUnsafeMapBag,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoUnsafeMapBag(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{(*ast.MapType)(nil)}
	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) {
			return true
		}

		mapType, ok := n.(*ast.MapType)
		if !ok {
			return true
		}

		if hasSafetyComment(pass, append([]ast.Node{mapType}, enclosingNodes(stack)...)...) {
			return true
		}

		if isEmptyInterfaceExpr(mapType.Key, pass.TypesInfo) {
			pass.Reportf(
				mapType.Key.Pos(),
				"map key type is any/interface{}; use a comparable concrete domain key type",
			)
		}

		if isEmptyInterfaceExpr(mapType.Value, pass.TypesInfo) {
			pass.Reportf(
				mapType.Value.Pos(),
				"map value type is any/interface{}; use a concrete struct, typed value, or string metadata map instead of an untyped bag",
			)
		}

		return true
	})

	return nil, nil
}
