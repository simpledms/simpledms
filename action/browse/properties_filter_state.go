package browse

type PropertiesFilterState struct {
	// TODO rename to Selected or Active or Enabled or without Prefix?
	// PropertyIDs    []int64                `url:"property_ids,omitempty"`
	PropertyValues []PropertyFilterValue `url:"properties,omitempty"`
}
