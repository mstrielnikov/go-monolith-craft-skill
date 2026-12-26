package rules

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoWidenThenAssertAnalyzer = &analysis.Analyzer{
	Name:     "no_widen_then_assert",
	Doc:      "rejects widening a statically known concrete value into any/interface{} and asserting it back",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoWidenThenAssert,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoWidenThenAssert(pass *analysis.Pass) (any, error) {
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

		checkBodyForWidenThenAssert(pass, body)
	})

	return nil, nil
}

func checkBodyForWidenThenAssert(pass *analysis.Pass, body *ast.BlockStmt) {
	widenedVars := make(map[*types.Var]token.Pos)

	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		// Do not cross into nested function literals; they are analyzed independently.
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}

		switch node := n.(type) {
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if i >= len(node.Values) {
					continue
				}
				v, ok := pass.TypesInfo.Defs[name].(*types.Var)
				if !ok || !isEmptyInterfaceType(v.Type()) {
					continue
				}
				if isConcreteWidenedExpr(pass, node.Values[i]) {
					widenedVars[v] = name.Pos()
				}
			}

		case *ast.AssignStmt:
			if len(node.Lhs) != len(node.Rhs) {
				return true
			}
			for i, lhs := range node.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				obj := pass.TypesInfo.ObjectOf(ident)
				v, ok := obj.(*types.Var)
				if !ok || !isEmptyInterfaceType(v.Type()) {
					continue
				}
				if isConcreteWidenedExpr(pass, node.Rhs[i]) {
					widenedVars[v] = ident.Pos()
				} else {
					delete(widenedVars, v)
				}
			}

		case *ast.TypeAssertExpr:
			base := unwrapParens(node.X)
			if isExplicitAnyConversionOfConcrete(pass, base) {
				pass.Reportf(
					node.Pos(),
					"value was explicitly widened to any/interface{} and immediately type-asserted; preserve the concrete type",
				)
				return true
			}

			ident, ok := base.(*ast.Ident)
			if !ok {
				return true
			}
			v, ok := pass.TypesInfo.Uses[ident].(*types.Var)
			if !ok {
				return true
			}
			if _, widened := widenedVars[v]; widened {
				pass.Reportf(
					node.Pos(),
					"variable %q was widened from a concrete type to any/interface{} and then asserted; keep the concrete type instead of laundering it through any",
					v.Name(),
				)
			}
		}

		return true
	})
}

func isConcreteWidenedExpr(pass *analysis.Pass, expr ast.Expr) bool {
	if expr == nil {
		return false
	}

	unwrapped := unwrapParens(expr)
	if isExplicitAnyConversionOfConcrete(pass, unwrapped) {
		return true
	}

	t := pass.TypesInfo.TypeOf(unwrapped)
	if t == nil {
		return false
	}
	if basic, ok := t.(*types.Basic); ok && basic.Kind() == types.UntypedNil {
		return false
	}

	return !isEmptyInterfaceType(t)
}

func isExplicitAnyConversionOfConcrete(pass *analysis.Pass, expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}

	tv, ok := pass.TypesInfo.Types[call.Fun]
	if !ok || !tv.IsType() || !isEmptyInterfaceType(tv.Type) {
		return false
	}

	argType := pass.TypesInfo.TypeOf(call.Args[0])
	if argType == nil {
		return false
	}
	if basic, ok := argType.(*types.Basic); ok && basic.Kind() == types.UntypedNil {
		return false
	}

	return !isEmptyInterfaceType(argType)
}

func unwrapParens(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}
