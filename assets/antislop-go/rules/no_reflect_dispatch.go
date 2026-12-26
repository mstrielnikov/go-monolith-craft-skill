package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoReflectDispatchAnalyzer = &analysis.Analyzer{
	Name:     "no_reflect_dispatch",
	Doc:      "rejects reflect imports in production code and ad-hoc type switches over any/interface{}",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoReflectDispatch,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoReflectDispatch(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.GenDecl)(nil),
		(*ast.TypeSwitchStmt)(nil),
	}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) {
			return
		}

		switch node := n.(type) {
		case *ast.GenDecl:
			if isTestFile(pass, node.Pos()) {
				return
			}
			for _, spec := range node.Specs {
				imp, ok := spec.(*ast.ImportSpec)
				if !ok || unquoteImportPath(imp) != "reflect" {
					continue
				}
				if hasSafetyComment(pass, imp, node) {
					continue
				}
				pass.Reportf(
					imp.Pos(),
					"importing reflect in production code bypasses static contracts; decode at the I/O boundary into typed structs or justify codec usage with `// SAFETY: <reason>`",
				)
			}

		case *ast.TypeSwitchStmt:
			ta := extractTypeSwitchAssert(node)
			if ta == nil {
				return
			}
			if !isEmptyInterfaceExpr(ta.X, pass.TypesInfo) {
				return
			}
			if hasSafetyComment(pass, node) {
				return
			}
			pass.Reportf(
				node.Pos(),
				"runtime type switch over any/interface{} narrows an unparsed representation; decode at the I/O boundary or branch on a sealed domain interface",
			)
		}
	})

	return nil, nil
}

func extractTypeSwitchAssert(stmt *ast.TypeSwitchStmt) *ast.TypeAssertExpr {
	if stmt == nil || stmt.Assign == nil {
		return nil
	}

	switch assign := stmt.Assign.(type) {
	case *ast.ExprStmt:
		ta, _ := assign.X.(*ast.TypeAssertExpr)
		return ta
	case *ast.AssignStmt:
		if len(assign.Rhs) == 1 {
			ta, _ := assign.Rhs[0].(*ast.TypeAssertExpr)
			return ta
		}
	}

	return nil
}
