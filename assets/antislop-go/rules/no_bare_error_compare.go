package rules

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoBareErrorCompareAnalyzer = &analysis.Analyzer{
	Name:     "no_bare_error_compare",
	Doc:      "rejects direct error equality comparisons (err == ErrX) and raw error type assertions in favor of errors.Is and errors.As",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoBareErrorCompare,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoBareErrorCompare(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.BinaryExpr)(nil),
		(*ast.TypeAssertExpr)(nil),
	}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) {
			return
		}

		switch node := n.(type) {
		case *ast.BinaryExpr:
			if node.Op != token.EQL && node.Op != token.NEQ {
				return
			}
			if isUntypedNilExpr(pass, node.X) || isUntypedNilExpr(pass, node.Y) {
				return
			}

			tx := pass.TypesInfo.TypeOf(node.X)
			ty := pass.TypesInfo.TypeOf(node.Y)
			if isErrorType(tx) && isErrorType(ty) {
				pass.Reportf(
					node.Pos(),
					"use errors.Is instead of direct error comparison (%s) so wrapped errors are matched reliably",
					node.Op.String(),
				)
			}

		case *ast.TypeAssertExpr:
			if node.Type == nil {
				return
			}
			if isErrorType(pass.TypesInfo.TypeOf(node.X)) {
				pass.Reportf(
					node.Pos(),
					"use errors.As instead of direct type assertion on error so wrapped errors are matched reliably",
				)
			}
		}
	})

	return nil, nil
}

func isUntypedNilExpr(pass *analysis.Pass, expr ast.Expr) bool {
	t := pass.TypesInfo.TypeOf(expr)
	if t == nil {
		return false
	}

	basic, ok := t.(*types.Basic)
	return ok && basic.Kind() == types.UntypedNil
}
