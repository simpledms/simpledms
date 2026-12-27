package browse

type PropertiesFilterState struct {
	// TODO rename to Selected or Active or Enabled or without Prefix?
	// PropertyIDs    []int64                `url:"property_ids,omitempty"`
	PropertyValues []PropertyFilterValue `url:"properties,omitempty"`
}

// PropertyFilterCount returns the number of fields that filter the list. A selected field without
// a value doesn't.
func (qq *PropertiesFilterState) PropertyFilterCount() int {
	count := 0
	for _, value := range qq.PropertyValues {
		if value.Value != "" {
			count++
		}
	}
	return count
}
