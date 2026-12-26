package rules

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

var NoInsecureTLSOrCORSAnalyzer = &analysis.Analyzer{
	Name:     "no_insecure_tls_or_cors",
	Doc:      "rejects tls.Config{InsecureSkipVerify: true}, weak TLS MinVersion (< TLS 1.2), and spec-invalid wildcard CORS combined with credentials",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoInsecureTLSOrCORS,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoInsecureTLSOrCORS(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.CompositeLit)(nil),
		(*ast.FuncDecl)(nil),
		(*ast.FuncLit)(nil),
	}

	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return true
		}

		switch node := n.(type) {
		case *ast.CompositeLit:
			if !isTLSConfigType(pass.TypesInfo.TypeOf(node)) {
				return true
			}
			checkTLSConfigLit(pass, node, stack)

		case *ast.FuncDecl:
			if node.Body != nil {
				checkWildcardCORSWithCredentials(pass, node.Body)
			}

		case *ast.FuncLit:
			if node.Body != nil {
				checkWildcardCORSWithCredentials(pass, node.Body)
			}
		}

		return true
	})

	return nil, nil
}

func isTLSConfigType(t types.Type) bool {
	if t == nil {
		return false
	}

	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}

	obj := named.Obj()
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "crypto/tls" && obj.Name() == "Config"
}

func checkTLSConfigLit(pass *analysis.Pass, lit *ast.CompositeLit, stack []ast.Node) {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		keyIdent, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}

		switch keyIdent.Name {
		case "InsecureSkipVerify":
			valIdent, ok := unwrapParens(kv.Value).(*ast.Ident)
			if !ok || valIdent.Name != "true" {
				continue
			}
			candidates := append([]ast.Node{kv, lit}, enclosingNodes(stack)...)
			if hasSafetyComment(pass, candidates...) {
				continue
			}
			pass.Reportf(
				kv.Pos(),
				"tls.Config{InsecureSkipVerify: true} disables certificate verification (MITM vulnerability); verify peer certificates or justify with `// SAFETY: <reason>`",
			)

		case "MinVersion":
			sel, ok := unwrapParens(kv.Value).(*ast.SelectorExpr)
			if !ok {
				continue
			}
			obj := pass.TypesInfo.Uses[sel.Sel]
			if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != "crypto/tls" {
				continue
			}
			switch sel.Sel.Name {
			case "VersionSSL30", "VersionTLS10", "VersionTLS11":
				candidates := append([]ast.Node{kv, lit}, enclosingNodes(stack)...)
				if hasSafetyComment(pass, candidates...) {
					continue
				}
				pass.Reportf(
					kv.Pos(),
					"tls.%s is deprecated and insecure; set MinVersion to tls.VersionTLS12 or tls.VersionTLS13",
					sel.Sel.Name,
				)
			}
		}
	}
}

func checkWildcardCORSWithCredentials(pass *analysis.Pass, body *ast.BlockStmt) {
	var wildcardOriginPos token.Pos
	var allowCredsPos token.Pos

	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}

		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}

		sel, ok := unwrapParens(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name != "Set" && sel.Sel.Name != "Add" && sel.Sel.Name != "Header" {
			return true
		}

		key, okKey := stringLiteralValue(call.Args[0])
		val, okVal := stringLiteralValue(call.Args[1])
		if !okKey || !okVal {
			return true
		}

		if strings.EqualFold(key, "Access-Control-Allow-Origin") && strings.TrimSpace(val) == "*" {
			wildcardOriginPos = call.Pos()
		}
		if strings.EqualFold(key, "Access-Control-Allow-Credentials") && strings.EqualFold(strings.TrimSpace(val), "true") {
			allowCredsPos = call.Pos()
		}

		return true
	})

	if wildcardOriginPos.IsValid() && allowCredsPos.IsValid() {
		pass.Reportf(
			allowCredsPos,
			"combining Access-Control-Allow-Origin: * with Access-Control-Allow-Credentials: true is invalid per Fetch/CORS spec; match origins against an explicit allowlist and set Vary: Origin",
		)
	}
}
