package rules

import (
	"strings"

	"golang.org/x/tools/go/analysis"
)

var bannedMockPackages = []string{
	"go.uber.org/mock/gomock",
	"github.com/golang/mock/gomock",
	"github.com/stretchr/testify/mock",
	"github.com/agiledragon/gomonkey",
	"bou.ke/monkey",
	"github.com/prashantv/gostub",
	"github.com/brahma-adshonor/gohook",
	"github.com/undefinedlabs/go-mpatch",
}

var NoMockFrameworkAnalyzer = &analysis.Analyzer{
	Name: "no_mock_framework",
	Doc:  "rejects mocking and monkey-patching frameworks in favor of narrow consumer interfaces and faithful in-memory fakes",
	Run:  runNoMockFramework,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoMockFramework(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		if isGeneratedFile(file) {
			continue
		}

		for _, imp := range file.Imports {
			importPath := unquoteImportPath(imp)
			if isBannedMockPackage(importPath) {
				pass.Reportf(
					imp.Pos(),
					"replace mocking/monkey-patching package %q with a narrow consumer interface and a faithful in-memory fake or contract test",
					importPath,
				)
			}
		}
	}

	return nil, nil
}

func isBannedMockPackage(importPath string) bool {
	for _, banned := range bannedMockPackages {
		if importPath == banned || strings.HasPrefix(importPath, banned+"/") {
			return true
		}
	}

	return false
}
