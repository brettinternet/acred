package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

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
		if json.Unmarshal(args, &value) == nil && uniqueKeys(args) && resolved.Validate(value) == nil &&
			json.Unmarshal(args, &in) == nil {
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

// foldKey is the same for keys that encoding/json takes for one another, as it
// matches them to the names of a struct without regard to case.
func foldKey(key string) string {
	// The least of the runes that fold to one another.
	return strings.Map(func(r rune) rune {
		least := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			least = min(least, other)
		}
		return least
	}, key)
}

// uniqueKeys reports whether no object in data, which is JSON, has a key twice.
// Decoding would keep the last and drop the other unnoticed. Keys that name the
// members of a struct are one whatever their case. Those of the objects under
// the names below are data, which the operations judge.
func uniqueKeys(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	var walk func(isData bool) bool
	walk = func(isData bool) bool {
		token, err := d.Token()
		if err != nil {
			return false
		}
		open, ok := token.(json.Delim)
		if !ok {
			return true
		}
		seen := map[string]bool{}
		for d.More() {
			holdsData := false
			if open == '{' {
				token, err := d.Token()
				key, ok := token.(string)
				if err != nil || !ok {
					return false
				}
				name := foldKey(key)
				if isData {
					name = key
				}
				if seen[name] {
					return false
				}
				seen[name] = true
				holdsData = slices.ContainsFunc([]string{"fields", "secret_fields", "match"}, func(m string) bool {
					return strings.EqualFold(key, m)
				})
			}
			if !walk(holdsData) {
				return false
			}
		}
		_, err = d.Token() // the closing delimiter
		return err == nil
	}
	return walk(false)
}

func schemaFor[T any]() *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err) // T is fixed at build time
	}
	return schema
}
