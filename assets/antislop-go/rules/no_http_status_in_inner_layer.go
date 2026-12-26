package rules

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoHTTPStatusInInnerLayerAnalyzer = &analysis.Analyzer{
	Name:     "no_http_status_in_inner_layer",
	Doc:      "rejects HTTP status codes and HTTPStatus mappers inside domain, app, or usecase layers",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoHTTPStatusInInnerLayer,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoHTTPStatusInInnerLayer(pass *analysis.Pass) (any, error) {
	layer := classifyPackageLayer(pass.Pkg.Path(), pass.Pkg.Name())
	if layer != layerDomain && layer != layerApp {
		return nil, nil
	}

	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.FuncDecl)(nil),
		(*ast.SelectorExpr)(nil),
	}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return
		}

		switch node := n.(type) {
		case *ast.FuncDecl:
			if node.Name == nil {
				return
			}
			lower := strings.ToLower(node.Name.Name)
			if lower == "httpstatus" || strings.HasSuffix(lower, "httpstatus") {
				pass.Reportf(
					node.Name.Pos(),
					"do not map HTTP status codes in %s inside domain/app/usecase; return domain errors or ErrorType/SlugError and map HTTP status codes in ports/http",
					node.Name.Name,
				)
			}

		case *ast.SelectorExpr:
			if !strings.HasPrefix(node.Sel.Name, "Status") {
				return
			}
			ident, ok := node.X.(*ast.Ident)
			if !ok {
				return
			}
			pkgName, ok := pass.TypesInfo.Uses[ident].(*types.PkgName)
			if !ok || pkgName.Imported().Path() != "net/http" {
				return
			}
			pass.Reportf(
				node.Pos(),
				"do not reference net/http.%s inside domain/app/usecase; translate errors to HTTP status codes solely in ports/http",
				node.Sel.Name,
			)
		}
	})

	return nil, nil
}
