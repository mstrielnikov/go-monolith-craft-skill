package rules_test

import (
	"testing"

	"antislop-go/rules"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestNoAnyContract(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoAnyContractAnalyzer, "noanycontract")
}

func TestNoUnsafeMapBag(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoUnsafeMapBagAnalyzer, "nounsafemapbag")
}

func TestNoWidenThenAssert(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoWidenThenAssertAnalyzer, "nowidenthenassert")
}

func TestRequireSafetyComment(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.RequireSafetyCommentAnalyzer, "requiresafetycomment")
}

func TestNoReflectDispatch(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoReflectDispatchAnalyzer, "noreflectdispatch")
}

func TestNoMockFramework(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoMockFrameworkAnalyzer, "nomockframework")
}

func TestNoSlopSymbolNames(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoSlopSymbolNamesAnalyzer, "noslopsymbolnames/good", "noslopsymbolnames/utils")
}

func TestNoBareErrorCompare(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoBareErrorCompareAnalyzer, "nobareerrorcompare")
}

func TestNoIgnoredRowsErr(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoIgnoredRowsErrAnalyzer, "noignoredrowserr")
}

func TestNoLayerViolation(t *testing.T) {
	t.Parallel()
	analysistest.Run(
		t,
		analysistest.TestData(),
		rules.NoLayerViolationAnalyzer,
		"example.com/shop/internal/orders/domain",
		"example.com/shop/internal/orders/app",
		"example.com/shop/internal/orders/ports",
	)
}

func TestNoAdapterCtorOutsideComposition(t *testing.T) {
	t.Parallel()
	analysistest.Run(
		t,
		analysistest.TestData(),
		rules.NoAdapterCtorOutsideCompositionAnalyzer,
		"example.com/ctorcheck/internal/orders/ports",
		"example.com/ctorcheck/internal/orders/service",
	)
}

func TestNoContextInStruct(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoContextInStructAnalyzer, "nocontextinstruct")
}

func TestNoHTTPStatusInInnerLayer(t *testing.T) {
	t.Parallel()
	analysistest.Run(
		t,
		analysistest.TestData(),
		rules.NoHTTPStatusInInnerLayerAnalyzer,
		"example.com/shop/internal/billing/usecase",
		"example.com/shop/internal/billing/ports",
	)
}

func TestNoDeprecatedWatermill(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoDeprecatedWatermillAnalyzer, "nodeprecatedwatermill")
}

func TestNoUnboundedHTTPServer(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoUnboundedHTTPServerAnalyzer, "nounbounedhttpserver")
}

func TestNoDefaultHTTPClient(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoDefaultHTTPClientAnalyzer, "nodefaulthttpclient")
}

func TestNoInsecureGRPC(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoInsecureGRPCAnalyzer, "noinsecuregrpc")
}

func TestNoRuntimePerfFootgun(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoRuntimePerfFootgunAnalyzer, "noruntimeperffootgun")
}

func TestNoInsecureTLSOrCORS(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoInsecureTLSOrCORSAnalyzer, "noinsecuretlsorcors")
}

func TestNoRawErrorResponse(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), rules.NoRawErrorResponseAnalyzer, "norawerrorresponse")
}

func TestRuleRegistries(t *testing.T) {
	t.Parallel()
	if got := len(rules.Generic()); got != 9 {
		t.Fatalf("expected 9 generic analyzers, got %d", got)
	}
	if got := len(rules.Architecture()); got != 5 {
		t.Fatalf("expected 5 architecture analyzers, got %d", got)
	}
	if got := len(rules.NetworkSecurity()); got != 6 {
		t.Fatalf("expected 6 network/security analyzers, got %d", got)
	}
	if got := len(rules.All()); got != 20 {
		t.Fatalf("expected 20 total analyzers, got %d", got)
	}
}
