package rules

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

const ginPackagePath = "github.com/gin-gonic/gin"

var NoUnboundedHTTPServerAnalyzer = &analysis.Analyzer{
	Name:     "no_unbounded_http_server",
	Doc:      "rejects http.ListenAndServe*, gin.Engine.Run*, and http.Server literals missing ReadHeaderTimeout",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoUnboundedHTTPServer,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoUnboundedHTTPServer(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.CallExpr)(nil),
		(*ast.CompositeLit)(nil),
	}

	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return true
		}

		switch node := n.(type) {
		case *ast.CallExpr:
			sel, ok := unwrapParens(node.Fun).(*ast.SelectorExpr)
			if !ok {
				return true
			}
			obj := pass.TypesInfo.Uses[sel.Sel]
			if obj == nil || obj.Pkg() == nil {
				return true
			}

			switch obj.Pkg().Path() {
			case "net/http":
				if sel.Sel.Name == "ListenAndServe" || sel.Sel.Name == "ListenAndServeTLS" {
					if hasSafetyComment(pass, append([]ast.Node{node}, enclosingNodes(stack)...)...) {
						return true
					}
					pass.Reportf(
						node.Pos(),
						"do not call http.%s directly (leaves all server timeouts unbounded); construct an explicit &http.Server{ReadHeaderTimeout: ...} instead",
						sel.Sel.Name,
					)
				}

			case ginPackagePath:
				switch sel.Sel.Name {
				case "Run", "RunTLS", "RunUnix", "RunFd", "RunListener":
					if hasSafetyComment(pass, append([]ast.Node{node}, enclosingNodes(stack)...)...) {
						return true
					}
					pass.Reportf(
						node.Pos(),
						"do not call (*gin.Engine).%s directly (leaves all server timeouts unbounded); mount the router inside an explicit &http.Server{ReadHeaderTimeout: ...} instead",
						sel.Sel.Name,
					)
				}
			}

		case *ast.CompositeLit:
			if !isHTTPServerType(pass.TypesInfo.TypeOf(node)) {
				return true
			}
			if hasCompositeField(node, "ReadHeaderTimeout") {
				return true
			}
			if hasSafetyComment(pass, append([]ast.Node{node}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				node.Pos(),
				"http.Server literal omits ReadHeaderTimeout (Slowloris DoS risk); set ReadHeaderTimeout (and ReadTimeout/IdleTimeout) explicitly",
			)
		}

		return true
	})

	return nil, nil
}

func isHTTPServerType(t types.Type) bool {
	if t == nil {
		return false
	}

	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}

	obj := named.Obj()
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "net/http" && obj.Name() == "Server"
}

func hasCompositeField(lit *ast.CompositeLit, fieldName string) bool {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if ident, ok := kv.Key.(*ast.Ident); ok && ident.Name == fieldName {
			return true
		}
	}

	return false
}
