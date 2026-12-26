package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

const (
	grpcPackagePath         = "google.golang.org/grpc"
	grpcInsecurePackagePath = "google.golang.org/grpc/credentials/insecure"
)

var NoInsecureGRPCAnalyzer = &analysis.Analyzer{
	Name:     "no_insecure_grpc",
	Doc:      "rejects plaintext gRPC credentials (insecure.NewCredentials, grpc.WithInsecure) in production code unless explicitly justified",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoInsecureGRPC,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoInsecureGRPC(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{(*ast.SelectorExpr)(nil)}
	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) || isTestFile(pass, n.Pos()) {
			return true
		}

		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		obj := pass.TypesInfo.Uses[sel.Sel]
		if obj == nil || obj.Pkg() == nil {
			return true
		}

		switch {
		case obj.Pkg().Path() == grpcInsecurePackagePath && sel.Sel.Name == "NewCredentials":
			if hasSafetyComment(pass, append([]ast.Node{sel}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				sel.Pos(),
				"plaintext gRPC credentials (insecure.NewCredentials) are forbidden in production; use credentials.NewTLS with TLS 1.2+/1.3 or justify mesh/dev usage with `// SAFETY: <reason>`",
			)

		case obj.Pkg().Path() == grpcPackagePath && sel.Sel.Name == "WithInsecure":
			if hasSafetyComment(pass, append([]ast.Node{sel}, enclosingNodes(stack)...)...) {
				return true
			}
			pass.Reportf(
				sel.Pos(),
				"deprecated plaintext grpc.WithInsecure is forbidden; use grpc.WithTransportCredentials(credentials.NewTLS(...))",
			)
		}

		return true
	})

	return nil, nil
}
