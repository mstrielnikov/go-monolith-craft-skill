package rules

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoDefaultHTTPClientAnalyzer = &analysis.Analyzer{
	Name:     "no_default_http_client",
	Doc:      "rejects http.DefaultClient, package-level http.Get/Post/PostForm/Head, and uncloned http.DefaultTransport",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoDefaultHTTPClient,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoDefaultHTTPClient(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{(*ast.SelectorExpr)(nil)}
	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return true
		}

		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		obj := pass.TypesInfo.Uses[sel.Sel]
		if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != "net/http" {
			return true
		}

		switch sel.Sel.Name {
		case "DefaultClient":
			if hasSafetyComment(pass, append([]ast.Node{sel}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				sel.Pos(),
				"do not use http.DefaultClient (zero timeout); construct a shared *http.Client with explicit Timeout and a tuned *http.Transport",
			)

		case "Get", "Post", "PostForm", "Head":
			// Ensure this is a package-level net/http function call, not a method on a typed client/header.
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkgName, ok := pass.TypesInfo.Uses[ident].(*types.PkgName)
			if !ok || pkgName.Imported().Path() != "net/http" {
				return true
			}
			if hasSafetyComment(pass, append([]ast.Node{sel}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				sel.Pos(),
				"do not call package-level http.%s (uses unbounded http.DefaultClient); use an explicit *http.Client with context.WithTimeout",
				sel.Sel.Name,
			)

		case "DefaultTransport":
			if isClonedDefaultTransport(stack) || hasSafetyComment(pass, append([]ast.Node{sel}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				sel.Pos(),
				"do not use http.DefaultTransport directly (MaxIdleConnsPerHost defaults to 2); clone it via http.DefaultTransport.(*http.Transport).Clone() and tune pooling/timeouts",
			)
		}

		return true
	})

	return nil, nil
}

// isClonedDefaultTransport allows the idiomatic pattern:
// `http.DefaultTransport.(*http.Transport).Clone()`.
func isClonedDefaultTransport(stack []ast.Node) bool {
	for i := len(stack) - 2; i >= 0; i-- {
		switch parent := stack[i].(type) {
		case *ast.ParenExpr, *ast.TypeAssertExpr:
			continue
		case *ast.SelectorExpr:
			return parent.Sel.Name == "Clone"
		default:
			return false
		}
	}

	return false
}
