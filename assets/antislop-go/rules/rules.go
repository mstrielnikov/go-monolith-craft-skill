package rules

import "golang.org/x/tools/go/analysis"

// Generic returns language-level Go anti-slop analyzers applicable to any Go backend.
func Generic() []*analysis.Analyzer {
	return []*analysis.Analyzer{
		NoAnyContractAnalyzer,
		NoUnsafeMapBagAnalyzer,
		NoWidenThenAssertAnalyzer,
		RequireSafetyCommentAnalyzer,
		NoReflectDispatchAnalyzer,
		NoMockFrameworkAnalyzer,
		NoSlopSymbolNamesAnalyzer,
		NoBareErrorCompareAnalyzer,
		NoIgnoredRowsErrAnalyzer,
	}
}

// Architecture returns Clean/Hexagonal MVC, tactical DDD, and Watermill EDA analyzers.
func Architecture() []*analysis.Analyzer {
	return []*analysis.Analyzer{
		NoLayerViolationAnalyzer,
		NoAdapterCtorOutsideCompositionAnalyzer,
		NoContextInStructAnalyzer,
		NoHTTPStatusInInnerLayerAnalyzer,
		NoDeprecatedWatermillAnalyzer,
	}
}

// NetworkSecurity returns framework-agnostic Go network performance and transport security analyzers.
func NetworkSecurity() []*analysis.Analyzer {
	return []*analysis.Analyzer{
		NoUnboundedHTTPServerAnalyzer,
		NoDefaultHTTPClientAnalyzer,
		NoInsecureGRPCAnalyzer,
		NoRuntimePerfFootgunAnalyzer,
		NoInsecureTLSOrCORSAnalyzer,
		NoRawErrorResponseAnalyzer,
	}
}

// All returns generic, architecture, and network/security analyzers.
func All() []*analysis.Analyzer {
	generic := Generic()
	arch := Architecture()
	netsec := NetworkSecurity()
	combined := make([]*analysis.Analyzer, 0, len(generic)+len(arch)+len(netsec))
	combined = append(combined, generic...)
	combined = append(combined, arch...)
	combined = append(combined, netsec...)
	return combined
}
