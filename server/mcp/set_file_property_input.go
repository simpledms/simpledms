package mcp

type SetFilePropertyInput struct {
	FileID          string  `json:"file_id" jsonschema:"Public file identifier"`
	PropertyID      string  `json:"property_id" jsonschema:"Public field identifier"`
	TextValue       *string `json:"text_value,omitempty" jsonschema:"Set exactly one value that matches the type of the field"`
	NumberValue     *int64  `json:"number_value,omitempty" jsonschema:"Whole number in the unit of the field"`
	MoneyMinorUnits *int64  `json:"money_minor_units,omitempty" jsonschema:"Amount in hundredths of the currency unit, for example 1050 for 10.50"`
	DateValue       *string `json:"date_value,omitempty" jsonschema:"Date in YYYY-MM-DD format"`
	CheckboxValue   *bool   `json:"checkbox_value,omitempty"`
}
