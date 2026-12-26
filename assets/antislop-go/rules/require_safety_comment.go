package rules

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var RequireSafetyCommentAnalyzer = &analysis.Analyzer{
	Name:     "require_safety_comment",
	Doc:      "bans chained type assertions and requires a SAFETY/INVARIANT comment on unchecked single-value type assertions and unsafe.* operations",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runRequireSafetyComment,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runRequireSafetyComment(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.TypeAssertExpr)(nil),
		(*ast.CallExpr)(nil),
	}

	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) {
			return true
		}

		switch node := n.(type) {
		case *ast.TypeAssertExpr:
			// Ignore type switches `x.(type)`.
			if node.Type == nil {
				return true
			}

			// Always ban chained type assertions `x.(A).(B)`.
			if _, chained := unwrapParens(node.X).(*ast.TypeAssertExpr); chained {
				pass.Reportf(
					node.Pos(),
					"chained type assertion fabricates type evidence; decode or narrow once at the boundary",
				)
				return true
			}

			// Avoid double-reporting the inner half of an already-flagged chained assertion.
			if isPartOfChainedAssertion(stack) {
				return true
			}

			// Comma-ok type assertions (`v, ok := x.(T)`) are checked at runtime.
			if isCommaOkAssertion(stack) {
				return true
			}

			candidates := append([]ast.Node{node}, enclosingNodes(stack)...)
			if !hasSafetyComment(pass, candidates...) {
				pass.Reportf(
					node.Pos(),
					"unchecked single-value type assertion can panic; use comma-ok (`v, ok := x.(T)`) or document the checked invariant with `// SAFETY: <reason>` immediately above",
				)
			}

		case *ast.CallExpr:
			if !isUnsafeOperation(pass, node) {
				return true
			}
			candidates := append([]ast.Node{node}, enclosingNodes(stack)...)
			if !hasSafetyComment(pass, candidates...) {
				pass.Reportf(
					node.Pos(),
					"unsafe operation requires a nearby `// SAFETY: <invariant>` comment justifying memory safety",
				)
			}
		}

		return true
	})

	return nil, nil
}

func isPartOfChainedAssertion(stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}

	for i := len(stack) - 2; i >= 0; i-- {
		if _, isParen := stack[i].(*ast.ParenExpr); isParen {
			continue
		}
		_, isTA := stack[i].(*ast.TypeAssertExpr)
		return isTA
	}

	return false
}

func isCommaOkAssertion(stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}

	// Walk past any surrounding parentheses to find the immediate parent assignment.
	for i := len(stack) - 2; i >= 0; i-- {
		if _, isParen := stack[i].(*ast.ParenExpr); isParen {
			continue
		}
		assign, ok := stack[i].(*ast.AssignStmt)
		if !ok {
			return false
		}
		return len(assign.Lhs) == 2 && len(assign.Rhs) == 1
	}

	return false
}

func isUnsafeOperation(pass *analysis.Pass, call *ast.CallExpr) bool {
	sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}

	switch sel.Sel.Name {
	case "Pointer", "Slice", "String", "Add", "SliceData", "StringData":
	default:
		return false
	}

	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}

	pkgName, ok := pass.TypesInfo.Uses[ident].(*types.PkgName)
	return ok && pkgName.Imported().Path() == "unsafe"
}
