package catalog

import (
	_ "embed"
	"encoding/json"
)

type Tool struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

//go:embed tools.json
var data []byte

func Available() []Tool {
	var tools []Tool
	if err := json.Unmarshal(data, &tools); err != nil {
		panic(err)
	}
	var available []Tool
	for _, tool := range tools {
		if tool.Status == "available" {
			available = append(available, tool)
		}
	}
	return available
}
