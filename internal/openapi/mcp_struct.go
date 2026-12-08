package openapi

import (
	"encoding/json"

	"github.com/gucodero/netman/internal/analysis"
	tagman "github.com/gucodero/tagman/gen"
)

type MCPArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
}

type MCPContract struct {
	InputSchema  json.RawMessage `json:"inputSchema,omitempty"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	Annotations  map[string]bool `json:"annotations,omitempty"`
	Arguments    []MCPArgument   `json:"arguments,omitempty"`
	URI          string          `json:"uri,omitempty"`
	MIME         string          `json:"mime,omitempty"`
}

// MCPContracts builds contracts independently of the HTTP OpenAPI document.
func MCPContracts(prog *analysis.Program, rules *tagman.Program) ([]MCPContract, error) {
	contracts := make([]MCPContract, 0, len(prog.MCPOperations))
	for _, op := range prog.MCPOperations {
		contract := MCPContract{Annotations: op.Annotations}
		if op.MIME != "" {
			contract.URI, contract.MIME = op.ID, op.MIME
		}
		for _, arg := range op.Arguments {
			contract.Arguments = append(contract.Arguments, MCPArgument{
				Name: arg.Name, Description: prog.Descriptions.Lookup(arg.Decl).Text, Required: arg.Required,
			})
		}
		if op.Kind == "tool" {
			g := operationGenerator(prog, rules)
			var err error
			contract.InputSchema, err = json.Marshal(g.mcpSchema(g.object(op.In), true))
			if err != nil {
				return nil, err
			}
			contract.OutputSchema, err = json.Marshal(g.mcpSchema(closedObject(object{"data": g.schema(op.Out)}, []string{"data"}), false))
			if err != nil {
				return nil, err
			}
		}
		contracts = append(contracts, contract)
	}
	return contracts, nil
}
