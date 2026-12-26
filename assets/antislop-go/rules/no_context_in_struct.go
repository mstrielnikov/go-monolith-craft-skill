package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoContextInStructAnalyzer = &analysis.Analyzer{
	Name:     "no_context_in_struct",
	Doc:      "rejects storing context.Context as a struct field; pass ctx as the first method parameter instead",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoContextInStruct,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoContextInStruct(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{(*ast.GenDecl)(nil)}
	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) {
			return
		}

		genDecl, ok := n.(*ast.GenDecl)
		if !ok {
			return
		}

		for _, spec := range genDecl.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}

			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil {
				continue
			}

			for _, field := range st.Fields.List {
				if !isContextType(pass.TypesInfo.TypeOf(field.Type)) {
					continue
				}
				if hasSafetyComment(pass, field, ts, genDecl) {
					continue
				}
				pass.Reportf(
					field.Type.Pos(),
					"do not store context.Context in struct %q; pass ctx context.Context explicitly as the first parameter of methods",
					ts.Name.Name,
				)
			}
		}
	})

	return nil, nil
}
