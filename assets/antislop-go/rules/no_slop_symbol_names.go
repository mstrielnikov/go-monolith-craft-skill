package rules

import (
	"go/ast"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var (
	bannedPackageNames = map[string]bool{
		"util":    true,
		"utils":   true,
		"helper":  true,
		"helpers": true,
		"misc":    true,
	}

	bannedTypeSuffixes = []string{
		"Helper",
		"Helpers",
		"Util",
		"Utils",
		"Misc",
		"Manager",
	}
)

var NoSlopSymbolNamesAnalyzer = &analysis.Analyzer{
	Name:     "no_slop_symbol_names",
	Doc:      "rejects low-signal non-domain names (shape, vague Helper/Util/Manager/Misc types, and junk package names)",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoSlopSymbolNames,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoSlopSymbolNames(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		if isGeneratedFile(file) {
			continue
		}

		pkgName := strings.TrimSuffix(file.Name.Name, "_test")
		if bannedPackageNames[strings.ToLower(pkgName)] {
			pass.Reportf(
				file.Name.Pos(),
				"package name %q is a low-signal grab-bag; name packages after their domain capability or bounded context",
				file.Name.Name,
			)
		}
	}

	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.TypeSpec)(nil),
		(*ast.FuncDecl)(nil),
		(*ast.ValueSpec)(nil),
	}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		if isPosInGeneratedFile(pass, n.Pos()) {
			return
		}

		switch node := n.(type) {
		case *ast.TypeSpec:
			checkForbiddenTerm(pass, node.Name)
			checkBannedTypeSuffix(pass, node.Name)

			if st, ok := node.Type.(*ast.StructType); ok && st.Fields != nil {
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						checkForbiddenTerm(pass, name)
					}
				}
			}

		case *ast.FuncDecl:
			if node.Name == nil {
				return
			}
			checkForbiddenTerm(pass, node.Name)

		case *ast.ValueSpec:
			for _, name := range node.Names {
				checkForbiddenTerm(pass, name)
			}
		}
	})

	return nil, nil
}

func checkForbiddenTerm(pass *analysis.Pass, ident *ast.Ident) {
	if ident == nil || ident.Name == "_" {
		return
	}

	if strings.Contains(strings.ToLower(ident.Name), "shape") {
		pass.Reportf(
			ident.Pos(),
			"rename symbol %q for its domain role; \"shape\" describes generic structure rather than domain ownership",
			ident.Name,
		)
	}
}

func checkBannedTypeSuffix(pass *analysis.Pass, ident *ast.Ident) {
	if ident == nil || ident.Name == "_" {
		return
	}

	for _, suffix := range bannedTypeSuffixes {
		if strings.HasSuffix(ident.Name, suffix) {
			pass.Reportf(
				ident.Pos(),
				"rename type %q using Ubiquitous Language; suffix %q hides responsibility instead of naming a domain role",
				ident.Name,
				suffix,
			)
			return
		}
	}
}
