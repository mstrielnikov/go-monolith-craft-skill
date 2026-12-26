package rules

import (
	"strings"

	"golang.org/x/tools/go/analysis"
)

var (
	domainBannedExternalPrefixes = []string{
		"net/http",
		"database/sql",
		"github.com/gin-gonic/",
		"github.com/go-chi/",
		"github.com/labstack/echo",
		"github.com/gofiber/",
		"github.com/jackc/pgx",
		"github.com/jmoiron/sqlx",
		"gorm.io/",
		"cloud.google.com/go/firestore",
		"google.golang.org/grpc",
		"github.com/ThreeDotsLabs/watermill",
	}

	appBannedExternalPrefixes = []string{
		"net/http",
		"database/sql",
		"github.com/gin-gonic/",
		"github.com/go-chi/",
		"github.com/labstack/echo",
		"github.com/gofiber/",
		"github.com/jackc/pgx",
		"github.com/jmoiron/sqlx",
		"gorm.io/",
		"cloud.google.com/go/firestore",
		"google.golang.org/grpc",
	}
)

var NoLayerViolationAnalyzer = &analysis.Analyzer{
	Name: "no_layer_violation",
	Doc:  "enforces Clean/Hexagonal MVC inward dependency boundaries across domain, app/usecase, ports/interface, and adapters/infrastructure",
	Run:  runNoLayerViolation,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoLayerViolation(pass *analysis.Pass) (any, error) {
	currentLayer := classifyPackageLayer(pass.Pkg.Path(), pass.Pkg.Name())
	if currentLayer != layerDomain && currentLayer != layerApp && currentLayer != layerPorts {
		return nil, nil
	}

	for _, file := range pass.Files {
		if isGeneratedFile(file) || isTestFile(pass, file.Pos()) {
			continue
		}

		for _, imp := range file.Imports {
			importPath := unquoteImportPath(imp)
			reason := layerViolationReason(currentLayer, importPath)
			if reason != "" {
				pass.Reportf(imp.Pos(), "%s (import %q)", reason, importPath)
			}
		}
	}

	return nil, nil
}

func layerViolationReason(current layerKind, importPath string) string {
	switch current {
	case layerDomain:
		if hasPathSegment(importPath, "app", "usecase", "ports", "interface", "adapters", "infrastructure", "service", "cmd") {
			return "domain layer must not import outer application, port, adapter, or composition packages"
		}
		if matchesAnyPrefix(importPath, domainBannedExternalPrefixes) {
			return "domain layer must remain pure of HTTP, SQL/ORM, gRPC, and broker frameworks"
		}

	case layerApp:
		if hasPathSegment(importPath, "ports", "interface", "adapters", "infrastructure", "service", "cmd") {
			return "application/usecase layer must not import delivery ports, concrete adapters, infrastructure, or composition packages"
		}
		if matchesAnyPrefix(importPath, appBannedExternalPrefixes) {
			return "application/usecase layer must depend on domain/port interfaces rather than HTTP, SQL/ORM, or gRPC packages"
		}

	case layerPorts:
		if hasPathSegment(importPath, "adapters", "infrastructure") {
			return "ports/interface layer must not import adapters or infrastructure directly; depend on consumer interfaces wired in service/cmd"
		}
	}

	return ""
}

func matchesAnyPrefix(importPath string, prefixes []string) bool {
	for _, prefix := range prefixes {
		trimmed := strings.TrimSuffix(prefix, "/")
		if importPath == trimmed || strings.HasPrefix(importPath, trimmed+"/") {
			return true
		}
	}

	return false
}
