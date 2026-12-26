package main

import (
	"fmt"
	"os"
	"strings"

	"antislop-go/rules"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/multichecker"
)

func main() {
	selected, filteredArgs, err := selectGroup(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	os.Args = append([]string{os.Args[0]}, filteredArgs...)
	multichecker.Main(selected...)
}

func selectGroup(args []string) ([]*analysis.Analyzer, []string, error) {
	group := "all"
	remaining := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case strings.HasPrefix(arg, "-group="):
			group = strings.TrimPrefix(arg, "-group=")
		case strings.HasPrefix(arg, "--group="):
			group = strings.TrimPrefix(arg, "--group=")
		case arg == "-group" || arg == "--group":
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("flag %s requires a value (all, generic, architecture, netsec)", arg)
			}
			i++
			group = args[i]
		default:
			remaining = append(remaining, arg)
		}
	}

	switch group {
	case "all":
		return rules.All(), remaining, nil
	case "generic":
		return rules.Generic(), remaining, nil
	case "architecture":
		return rules.Architecture(), remaining, nil
	case "netsec":
		return rules.NetworkSecurity(), remaining, nil
	default:
		return nil, nil, fmt.Errorf("unknown -group %q: expected all, generic, architecture, or netsec", group)
	}
}
