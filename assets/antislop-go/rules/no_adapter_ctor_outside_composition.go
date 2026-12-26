package rules

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoAdapterCtorOutsideCompositionAnalyzer = &analysis.Analyzer{
	Name:     "no_adapter_ctor_outside_composition",
	Doc:      "restricts calling concrete adapter/infrastructure New* constructors to composition roots (cmd/, service/, bootstrap/, wire/, main, tests)",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoAdapterCtorOutsideComposition,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoAdapterCtorOutsideComposition(pass *analysis.Pass) (any, error) {
	currentLayer := classifyPackageLayer(pass.Pkg.Path(), pass.Pkg.Name())
	if currentLayer == layerComposition || currentLayer == layerAdapters {
		return nil, nil
	}

	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{(*ast.CallExpr)(nil)}
	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return
		}

		call, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}

		sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
		if !ok || !strings.HasPrefix(sel.Sel.Name, "New") {
			return
		}

		ident, ok := sel.X.(*ast.Ident)
		if !ok {
			return
		}

		pkgName, ok := pass.TypesInfo.Uses[ident].(*types.PkgName)
		if !ok {
			return
		}

		importedPath := pkgName.Imported().Path()
		if !hasPathSegment(importedPath, "adapters", "infrastructure") {
			return
		}

		pass.Reportf(
			call.Pos(),
			"do not call adapter/infrastructure constructor %s.%s outside composition roots (cmd/, service/); inject a consumer interface instead",
			ident.Name,
			sel.Sel.Name,
		)
	})

	return nil, nil
}
