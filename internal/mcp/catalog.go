package mcp

import "fmt"

// catalog is every tool of the server (docs/MCP-PLAN.md M4).
func catalog() []*tool {
	var out []*tool
	for _, area := range [][]*tool{accountTools(), repoTools(), codeTools(), issueTools(), pullTools(),
		actionsTools(), {apiRequestTool()}} {
		out = append(out, area...)
	}
	return out
}

func errMissing(k string) error { return fmt.Errorf("argument %s is required", k) }
