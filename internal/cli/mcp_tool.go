package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addTool registers a tool whose arguments may hold a secret, put there by
// mistake or not. The SDK's schema errors quote the values and keys they reject,
// so the handler is a raw one that validates for itself: its error names only
// what the tool takes. A nil InputSchema is inferred from In.
func addTool[In, Out any](server *mcp.Server, tool *mcp.Tool, takes string, run func(context.Context, In) (Out, error)) {
	input, _ := tool.InputSchema.(*jsonschema.Schema)
	if input == nil {
		input = schemaFor[In]()
		tool.InputSchema = input
	}
	resolved, err := input.Resolve(nil)
	if err != nil {
		panic(err) // In is fixed at build time
	}
	tool.OutputSchema = schemaFor[Out]()
	invalid := &usageError{msg: "invalid arguments: " + tool.Name + " takes " + takes + ", each of the type in its schema"}

	server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in In
		var out Out
		args := req.Params.Arguments
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		var value map[string]any
		var err error = invalid
		if json.Unmarshal(args, &value) == nil && resolved.Validate(value) == nil && json.Unmarshal(args, &in) == nil {
			out, err = run(ctx, in)
		}
		res := &mcp.CallToolResult{}
		if err != nil {
			res.SetError(err)
			return res, nil
		}
		data, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("encode %s result: %w", tool.Name, err)
		}
		res.Content = []mcp.Content{&mcp.TextContent{Text: string(data)}}
		res.StructuredContent = json.RawMessage(data)
		return res, nil
	})
}

func schemaFor[T any]() *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err) // T is fixed at build time
	}
	return schema
}
