package rules

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoIgnoredRowsErrAnalyzer = &analysis.Analyzer{
	Name:     "no_ignored_rows_err",
	Doc:      "requires checking rows.Err() after iterating with rows.Next()",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoIgnoredRowsErr,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoIgnoredRowsErr(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.FuncDecl)(nil),
		(*ast.FuncLit)(nil),
	}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) {
			return
		}

		var body *ast.BlockStmt
		switch fn := n.(type) {
		case *ast.FuncDecl:
			body = fn.Body
		case *ast.FuncLit:
			body = fn.Body
		}
		if body == nil {
			return
		}

		checkBodyRowsErr(pass, body)
	})

	return nil, nil
}

func checkBodyRowsErr(pass *analysis.Pass, body *ast.BlockStmt) {
	checkedVars := make(map[*types.Var]bool)

	// Collect all cursor variables whose Err() method is called in this function body.
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}

		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Err" {
			return true
		}

		ident, ok := unwrapParens(sel.X).(*ast.Ident)
		if !ok {
			return true
		}

		if v, ok := pass.TypesInfo.Uses[ident].(*types.Var); ok {
			checkedVars[v] = true
		}

		return true
	})

	// Flag every `for rows.Next()` loop whose cursor variable never checks `rows.Err()`.
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}

		forStmt, ok := n.(*ast.ForStmt)
		if !ok || forStmt.Cond == nil {
			return true
		}

		call, ok := unwrapParens(forStmt.Cond).(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Next" {
			return true
		}

		ident, ok := unwrapParens(sel.X).(*ast.Ident)
		if !ok {
			return true
		}

		v, ok := pass.TypesInfo.Uses[ident].(*types.Var)
		if !ok {
			return true
		}

		if !isRowsCursorType(pass.Pkg, v.Type()) {
			return true
		}

		if !checkedVars[v] && !hasSafetyComment(pass, forStmt) {
			pass.Reportf(
				forStmt.Cond.Pos(),
				"loop iterates %s.Next() without checking %s.Err(); check %s.Err() after the loop so stream and scan failures are not silently dropped",
				v.Name(),
				v.Name(),
				v.Name(),
			)
		}

		return true
	})
}

func isRowsCursorType(pkg *types.Package, t types.Type) bool {
	if t == nil {
		return false
	}

	nextObj, _, _ := types.LookupFieldOrMethod(t, true, pkg, "Next")
	errObj, _, _ := types.LookupFieldOrMethod(t, true, pkg, "Err")
	if nextObj == nil || errObj == nil {
		return false
	}

	nextFn, ok := nextObj.(*types.Func)
	if !ok {
		return false
	}
	errFn, ok := errObj.(*types.Func)
	if !ok {
		return false
	}

	nextSig, ok := nextFn.Type().(*types.Signature)
	if !ok || nextSig.Params().Len() != 0 || nextSig.Results().Len() != 1 {
		return false
	}
	nextRes, ok := nextSig.Results().At(0).Type().Underlying().(*types.Basic)
	if !ok || nextRes.Kind() != types.Bool {
		return false
	}

	errSig, ok := errFn.Type().(*types.Signature)
	if !ok || errSig.Params().Len() != 0 || errSig.Results().Len() != 1 {
		return false
	}

	return isErrorType(errSig.Results().At(0).Type())
}
