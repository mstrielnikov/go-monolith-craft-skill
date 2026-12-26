package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

const (
	watermillMessagePkg = "github.com/ThreeDotsLabs/watermill/message"
	watermillCQRSPkg    = "github.com/ThreeDotsLabs/watermill/components/cqrs"
)

var deprecatedWatermillCQRS = map[string]string{
	"NewFacade":           "do not use deprecated cqrs.NewFacade; compose CommandBus, EventBus, CommandProcessor, and EventProcessor explicitly with *WithConfig constructors",
	"NewCommandBus":       "use cqrs.NewCommandBusWithConfig instead of deprecated cqrs.NewCommandBus",
	"NewEventBus":         "use cqrs.NewEventBusWithConfig instead of deprecated cqrs.NewEventBus",
	"NewCommandProcessor": "use cqrs.NewCommandProcessorWithConfig instead of deprecated cqrs.NewCommandProcessor",
	"NewEventProcessor":   "use cqrs.NewEventProcessorWithConfig instead of deprecated cqrs.NewEventProcessor",
	"ProtobufMarshaler":   "use cqrs.ProtoMarshaler (google.golang.org/protobuf) instead of deprecated gogo cqrs.ProtobufMarshaler",
}

var NoDeprecatedWatermillAnalyzer = &analysis.Analyzer{
	Name:     "no_deprecated_watermill",
	Doc:      "enforces modern Watermill router, CQRS *WithConfig, ProtoMarshaler, and context-preserving NewMessageWithContext contracts",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runNoDeprecatedWatermill,
}

// SAFETY: golang.org/x/tools/go/analysis.Analyzer.Run requires a (any, error) return signature.
func runNoDeprecatedWatermill(pass *analysis.Pass) (any, error) {
	insp, ok := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	if !ok {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.SelectorExpr)(nil),
		(*ast.CallExpr)(nil),
	}

	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push || isPosInGeneratedFile(pass, n.Pos()) {
			return true
		}

		switch node := n.(type) {
		case *ast.SelectorExpr:
			obj := pass.TypesInfo.Uses[node.Sel]
			if obj == nil || obj.Pkg() == nil {
				return true
			}

			switch obj.Pkg().Path() {
			case watermillCQRSPkg:
				if msg, deprecated := deprecatedWatermillCQRS[node.Sel.Name]; deprecated {
					pass.Reportf(node.Pos(), "%s", msg)
				}

			case watermillMessagePkg:
				if node.Sel.Name == "AddNoPublisherHandler" {
					pass.Reportf(
						node.Pos(),
						"use Router.AddConsumerHandler instead of deprecated Router.AddNoPublisherHandler",
					)
				}
			}

		case *ast.CallExpr:
			sel, ok := unwrapParens(node.Fun).(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "NewMessage" {
				return true
			}

			obj := pass.TypesInfo.Uses[sel.Sel]
			if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != watermillMessagePkg {
				return true
			}

			if !enclosingFuncHasContextParam(pass, stack) {
				return true
			}

			if hasSafetyComment(pass, append([]ast.Node{node}, enclosingNodes(stack)...)...) {
				return true
			}

			pass.Reportf(
				node.Pos(),
				"use message.NewMessageWithContext(ctx, ...) when a context.Context is in scope so trace and cancellation context are preserved",
			)
		}

		return true
	})

	return nil, nil
}

func enclosingFuncHasContextParam(pass *analysis.Pass, stack []ast.Node) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		var ft *ast.FuncType
		switch fn := stack[i].(type) {
		case *ast.FuncDecl:
			ft = fn.Type
		case *ast.FuncLit:
			ft = fn.Type
		default:
			continue
		}

		if ft == nil || ft.Params == nil {
			return false
		}
		for _, field := range ft.Params.List {
			t := pass.TypesInfo.TypeOf(field.Type)
			if isContextType(t) {
				return true
			}
		}
		return false
	}

	return false
}
