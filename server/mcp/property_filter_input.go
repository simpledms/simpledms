package mcp

type PropertyFilterInput struct {
	PropertyID         string  `json:"property_id" jsonschema:"Public field identifier"`
	Operator           string  `json:"operator" jsonschema:"Text: equals, contains, or starts_with. Number, Money, and Date: equals, greater_than, less_than, greater_than_or_equal, less_than_or_equal, or between. Checkbox: equals or is_checked"`
	TextValue          *string `json:"text_value,omitempty" jsonschema:"Up to 1000 characters"`
	NumberValue        *int64  `json:"number_value,omitempty" jsonschema:"Whole number in the unit of the field"`
	MoneyMinorUnits    *int64  `json:"money_minor_units,omitempty" jsonschema:"Amount in hundredths of the currency unit, for example 1050 for 10.50"`
	DateValue          *string `json:"date_value,omitempty" jsonschema:"Date in YYYY-MM-DD format"`
	CheckboxValue      *bool   `json:"checkbox_value,omitempty"`
	EndNumberValue     *int64  `json:"end_number_value,omitempty" jsonschema:"Upper limit of between"`
	EndMoneyMinorUnits *int64  `json:"end_money_minor_units,omitempty" jsonschema:"Upper limit of between, in hundredths of the currency unit"`
	EndDateValue       *string `json:"end_date_value,omitempty" jsonschema:"Upper limit of between, in YYYY-MM-DD format"`
}
