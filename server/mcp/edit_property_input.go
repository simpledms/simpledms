package mcp

type EditPropertyInput struct {
	PropertyID string  `json:"property_id"`
	Name       string  `json:"name" jsonschema:"Up to 300 characters"`
	Unit       *string `json:"unit,omitempty" jsonschema:"Omit to preserve the current unit; empty clears it"`
}
