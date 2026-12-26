package rules

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoRawErrorResponseAnalyzer = &analysis.Analyzer{
	Name:     "no_raw_error_response",
	Doc:      "rejects leaking raw err.Error() strings into HTTP error responses (e.g., SQL/driver errors exposed to API clients)",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoRawErrorResponse,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoRawErrorResponse(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{(*ast.CallExpr)(nil)}
	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return true
		}

		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		if isHTTPErrorCallWithRawErr(pass, call) {
			if hasSafetyComment(pass, append([]ast.Node{call}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				call.Pos(),
				"do not pass raw err.Error() to http.Error; log the wrapped error server-side and return a safe static message or SlugError",
			)
			return true
		}

		if isServerErrorResponseWithRawErr(pass, call) {
			if hasSafetyComment(pass, append([]ast.Node{call}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				call.Pos(),
				"do not expose raw err.Error() in a 5xx HTTP error response (leaks SQL/driver internals); log the wrapped error server-side and return a safe generic message",
			)
		}

		return true
	})

	return nil, nil
}

func isHTTPErrorCallWithRawErr(pass *analysis.Pass, call *ast.CallExpr) bool {
	if len(call.Args) < 2 {
		return false
	}

	sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" {
		return false
	}

	obj := pass.TypesInfo.Uses[sel.Sel]
	if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != "net/http" {
		return false
	}

	return containsErrDotErrorCall(pass, call.Args[1])
}

func isServerErrorResponseWithRawErr(pass *analysis.Pass, call *ast.CallExpr) bool {
	has5xxStatus := false
	hasRawErr := false

	for _, arg := range call.Args {
		if is5xxStatusArg(pass, arg) {
			has5xxStatus = true
		}
		if containsErrDotErrorCall(pass, arg) {
			hasRawErr = true
		}
	}

	return has5xxStatus && hasRawErr
}

func is5xxStatusArg(pass *analysis.Pass, expr ast.Expr) bool {
	expr = unwrapParens(expr)

	if sel, ok := expr.(*ast.SelectorExpr); ok {
		obj := pass.TypesInfo.Uses[sel.Sel]
		if obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "net/http" {
			switch sel.Sel.Name {
			case "StatusInternalServerError", "StatusBadGateway", "StatusServiceUnavailable", "StatusGatewayTimeout", "StatusNotImplemented":
				return true
			}
		}
	}

	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
		v, err := strconv.Atoi(lit.Value)
		if err == nil && v >= 500 && v <= 599 {
			return true
		}
	}

	return false
}

func containsErrDotErrorCall(pass *analysis.Pass, expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}

		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return true
		}

		sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Error" {
			return true
		}

		recvType := pass.TypesInfo.TypeOf(sel.X)
		if recvType == nil {
			return true
		}
		// Allow explicitly typed SlugErrorer.Slug() (doesn't match .Error()); flag raw error.Error().
		if isErrorType(recvType) && !isPackageIdent(pass, sel.X) {
			found = true
			return false
		}

		return true
	})

	return found
}

func isPackageIdent(pass *analysis.Pass, expr ast.Expr) bool {
	ident, ok := unwrapParens(expr).(*ast.Ident)
	if !ok {
		return false
	}

	_, isPkg := pass.TypesInfo.Uses[ident].(*types.PkgName)
	return isPkg
}
