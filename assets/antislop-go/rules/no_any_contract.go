package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoAnyContractAnalyzer = &analysis.Analyzer{
	Name:     "no_any_contract",
	Doc:      "rejects any/interface{} in function signatures, struct fields, and type aliases",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoAnyContract,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoAnyContract(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.FuncDecl)(nil),
		(*ast.FuncLit)(nil),
		(*ast.GenDecl)(nil),
	}

	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) {
			return true
		}

		switch node := n.(type) {
		case *ast.FuncDecl:
			if hasSafetyComment(pass, node) || isSQLScannerMethod(pass, node) {
				return true
			}
			checkFuncTypeAny(pass, node.Type, node)

		case *ast.FuncLit:
			if hasSafetyComment(pass, enclosingNodes(stack)...) {
				return true
			}
			checkFuncTypeAny(pass, node.Type, node)

		case *ast.GenDecl:
			for _, spec := range node.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if hasSafetyComment(pass, ts, node) {
					continue
				}

				if isEmptyInterfaceExpr(ts.Type, pass.TypesInfo) {
					pass.Reportf(
						ts.Type.Pos(),
						"type %q resolves to any/interface{}; declare a concrete type or behavior interface instead",
						ts.Name.Name,
					)
					continue
				}

				st, ok := ts.Type.(*ast.StructType)
				if !ok || st.Fields == nil {
					continue
				}
				for _, field := range st.Fields.List {
					if hasSafetyComment(pass, field) {
						continue
					}
					if _, isMap := field.Type.(*ast.MapType); isMap {
						// Covered by no_unsafe_map_bag to avoid duplicate reports.
						continue
					}
					if containsDirectEmptyInterface(pass, field.Type) {
						pass.Reportf(
							field.Type.Pos(),
							"struct field in %q uses any/interface{}; use a concrete domain type or typed interface",
							ts.Name.Name,
						)
					}
				}
			}
		}

		return true
	})

	return nil, nil
}

func checkFuncTypeAny(pass *analysis.Pass, ft *ast.FuncType, owner ast.Node) {
	if ft == nil {
		return
	}

	if ft.Params != nil {
		for _, field := range ft.Params.List {
			if hasSafetyComment(pass, field, owner) {
				continue
			}
			if _, isMap := field.Type.(*ast.MapType); isMap {
				continue
			}
			if containsDirectEmptyInterface(pass, field.Type) {
				pass.Reportf(
					field.Type.Pos(),
					"function parameter uses any/interface{}; accept a concrete type, generic type parameter, or narrow behavior interface",
				)
			}
		}
	}

	if ft.Results != nil {
		for _, field := range ft.Results.List {
			if hasSafetyComment(pass, field, owner) {
				continue
			}
			if _, isMap := field.Type.(*ast.MapType); isMap {
				continue
			}
			if containsDirectEmptyInterface(pass, field.Type) {
				pass.Reportf(
					field.Type.Pos(),
					"function return type uses any/interface{}; return a concrete type, generic type parameter, or narrow behavior interface",
				)
			}
		}
	}
}

func containsDirectEmptyInterface(pass *analysis.Pass, expr ast.Expr) bool {
	if expr == nil {
		return false
	}

	switch e := expr.(type) {
	case *ast.Ellipsis:
		return containsDirectEmptyInterface(pass, e.Elt)
	case *ast.StarExpr:
		return containsDirectEmptyInterface(pass, e.X)
	case *ast.ArrayType:
		return containsDirectEmptyInterface(pass, e.Elt)
	case *ast.ChanType:
		return containsDirectEmptyInterface(pass, e.Value)
	case *ast.MapType:
		return false
	default:
		return isEmptyInterfaceExpr(expr, pass.TypesInfo)
	}
}

func isSQLScannerMethod(pass *analysis.Pass, fd *ast.FuncDecl) bool {
	if fd.Recv == nil || fd.Name == nil || fd.Name.Name != "Scan" || fd.Type == nil {
		return false
	}
	if fd.Type.Params == nil || fd.Type.Params.NumFields() != 1 {
		return false
	}
	if fd.Type.Results == nil || fd.Type.Results.NumFields() != 1 {
		return false
	}

	paramType := pass.TypesInfo.TypeOf(fd.Type.Params.List[0].Type)
	resultType := pass.TypesInfo.TypeOf(fd.Type.Results.List[0].Type)
	return isEmptyInterfaceType(paramType) && isErrorType(resultType)
}

func enclosingNodes(stack []ast.Node) []ast.Node {
	nodes := make([]ast.Node, 0, len(stack))
	for i := len(stack) - 1; i >= 0; i-- {
		switch stack[i].(type) {
		case ast.Stmt, ast.Decl, *ast.ValueSpec, *ast.TypeSpec, *ast.KeyValueExpr, *ast.CallExpr:
			nodes = append(nodes, stack[i])
		}
	}

	return nodes
}
