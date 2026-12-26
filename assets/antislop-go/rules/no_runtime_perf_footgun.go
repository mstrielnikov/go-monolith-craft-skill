package rules

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoRuntimePerfFootgunAnalyzer = &analysis.Analyzer{
	Name:     "no_runtime_perf_footgun",
	Doc:      "rejects container-unsafe GOMAXPROCS(NumCPU()), STW runtime.ReadMemStats, and HTTP/2-breaking manual Transfer-Encoding: chunked headers",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoRuntimePerfFootgun,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoRuntimePerfFootgun(pass *analysis.Pass) (any, error) {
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

		sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return true
		}

		obj := pass.TypesInfo.Uses[sel.Sel]
		if obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "runtime" {
			switch sel.Sel.Name {
			case "GOMAXPROCS":
				if len(call.Args) == 1 && isRuntimeNumCPUCall(pass, call.Args[0]) {
					if hasSafetyComment(pass, append([]ast.Node{call}, enclosingNodes(stack)...)...) {
						return true
					}
					pass.Reportf(
						call.Pos(),
						"do not call runtime.GOMAXPROCS(runtime.NumCPU()); it ignores Linux container cgroup CPU quotas and overrides Go 1.25+ automatic container-aware GOMAXPROCS",
					)
				}

			case "ReadMemStats":
				if hasSafetyComment(pass, append([]ast.Node{call}, enclosingNodes(stack)...)...) {
					return true
				}
				pass.Reportf(
					call.Pos(),
					"runtime.ReadMemStats triggers a Stop-The-World pause; read memory and GC gauges lock-free via runtime/metrics instead",
				)
			}
			return true
		}

		// Catch manual `Transfer-Encoding: chunked` header writes across net/http, chi, gin, fiber, etc.
		if (sel.Sel.Name == "Set" || sel.Sel.Name == "Add" || sel.Sel.Name == "Header") && len(call.Args) == 2 {
			key, okKey := stringLiteralValue(call.Args[0])
			val, okVal := stringLiteralValue(call.Args[1])
			if okKey && okVal && strings.EqualFold(key, "Transfer-Encoding") && strings.Contains(strings.ToLower(val), "chunked") {
				if hasSafetyComment(pass, append([]ast.Node{call}, enclosingNodes(stack)...)...) {
					return true
				}
				pass.Reportf(
					call.Pos(),
					"do not manually set Transfer-Encoding: chunked (violates HTTP/2 RFC 9113 and causes ERR_HTTP2_PROTOCOL_ERROR); let net/http frame responses and flush via http.NewResponseController(w).Flush()",
				)
			}
		}

		return true
	})

	return nil, nil
}

func isRuntimeNumCPUCall(pass *analysis.Pass, expr ast.Expr) bool {
	call, ok := unwrapParens(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}

	sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "NumCPU" {
		return false
	}

	obj := pass.TypesInfo.Uses[sel.Sel]
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "runtime"
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := unwrapParens(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}

	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}

	return val, true
}
