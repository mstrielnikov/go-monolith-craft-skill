package rules

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
)

var (
	safetyMarkerPattern  = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(?:SAFETY|INVARIANT)\s*:\s*\S`)
	generatedFilePattern = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
)

type layerKind int

const (
	layerUnknown layerKind = iota
	layerDomain
	layerApp
	layerPorts
	layerAdapters
	layerComposition
)

func isGeneratedFile(file *ast.File) bool {
	if file == nil {
		return false
	}

	for _, cg := range file.Comments {
		if cg.Pos() > file.Package {
			break
		}
		for _, c := range cg.List {
			if generatedFilePattern.MatchString(strings.TrimSpace(c.Text)) {
				return true
			}
		}
	}

	return false
}

func fileForPos(pass *analysis.Pass, pos token.Pos) *ast.File {
	if !pos.IsValid() {
		return nil
	}

	target := pass.Fset.File(pos)
	if target == nil {
		return nil
	}

	for _, f := range pass.Files {
		if pass.Fset.File(f.Pos()) == target {
			return f
		}
	}

	return nil
}

func isPosInGeneratedFile(pass *analysis.Pass, pos token.Pos) bool {
	return isGeneratedFile(fileForPos(pass, pos))
}

func isTestFile(pass *analysis.Pass, pos token.Pos) bool {
	if !pos.IsValid() {
		return false
	}

	return strings.HasSuffix(pass.Fset.Position(pos).Filename, "_test.go")
}

func unquoteImportPath(spec *ast.ImportSpec) string {
	if spec == nil || spec.Path == nil {
		return ""
	}

	unquoted, err := strconv.Unquote(spec.Path.Value)
	if err != nil {
		return strings.Trim(spec.Path.Value, `"`)
	}

	return unquoted
}

func isEmptyInterfaceType(t types.Type) bool {
	if t == nil {
		return false
	}

	unaliased := types.Unalias(t)
	if _, isParam := unaliased.(*types.TypeParam); isParam {
		return false
	}

	iface, ok := unaliased.Underlying().(*types.Interface)
	if !ok {
		return false
	}

	return iface.Empty() && iface.NumMethods() == 0 && iface.NumEmbeddeds() == 0
}

func isEmptyInterfaceExpr(expr ast.Expr, info *types.Info) bool {
	if expr == nil || info == nil {
		return false
	}

	return isEmptyInterfaceType(info.TypeOf(expr))
}

func isErrorType(t types.Type) bool {
	if t == nil {
		return false
	}

	errObj := types.Universe.Lookup("error")
	if errObj == nil {
		return false
	}

	errIface, ok := errObj.Type().Underlying().(*types.Interface)
	if !ok {
		return false
	}

	return types.Identical(t, errObj.Type()) || types.Implements(t, errIface)
}

func isContextType(t types.Type) bool {
	if t == nil {
		return false
	}

	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}

	obj := named.Obj()
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "context" && obj.Name() == "Context"
}

// hasSafetyComment checks whether any of the given candidate AST nodes has a nearby
// preceding or inline `SAFETY:` / `INVARIANT:` comment with a non-empty justification.
func hasSafetyComment(pass *analysis.Pass, nodes ...ast.Node) bool {
	for _, n := range nodes {
		if n == nil || !n.Pos().IsValid() {
			continue
		}

		file := fileForPos(pass, n.Pos())
		if file == nil {
			continue
		}

		nodeStartLine := pass.Fset.Position(n.Pos()).Line
		nodeEndLine := pass.Fset.Position(n.End()).Line

		for _, cg := range file.Comments {
			cgStartLine := pass.Fset.Position(cg.Pos()).Line
			cgEndLine := pass.Fset.Position(cg.End()).Line

			// Comment block immediately above the node (allowing 0 blank lines) or inline on the node.
			immediatelyAbove := cgEndLine == nodeStartLine-1 || cgEndLine == nodeStartLine
			inlineOnNode := cgStartLine >= nodeStartLine && cgEndLine <= nodeEndLine
			if !immediatelyAbove && !inlineOnNode {
				continue
			}

			for _, c := range cg.List {
				if safetyMarkerPattern.MatchString(c.Text) {
					return true
				}
			}
		}
	}

	return false
}

func splitPathSegments(pkgPath string) []string {
	normalized := filepath.ToSlash(pkgPath)
	raw := strings.Split(normalized, "/")
	segments := make([]string, 0, len(raw))
	for _, s := range raw {
		if s != "" {
			segments = append(segments, strings.ToLower(s))
		}
	}

	return segments
}

func hasPathSegment(pkgPath string, targets ...string) bool {
	segments := splitPathSegments(pkgPath)
	for _, seg := range segments {
		for _, target := range targets {
			if seg == target {
				return true
			}
		}
	}

	return false
}

func classifyPackageLayer(pkgPath, pkgName string) layerKind {
	if pkgName == "main" || hasPathSegment(pkgPath, "cmd", "service", "bootstrap", "wire") {
		return layerComposition
	}
	if hasPathSegment(pkgPath, "domain") {
		return layerDomain
	}
	if hasPathSegment(pkgPath, "app", "usecase") {
		return layerApp
	}
	if hasPathSegment(pkgPath, "ports", "interface") {
		return layerPorts
	}
	if hasPathSegment(pkgPath, "adapters", "infrastructure") {
		return layerAdapters
	}

	return layerUnknown
}
