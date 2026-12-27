//go:generate go tool enumer -type=Plan -sql -ent -json -empty_string -output=plan.gen.go
package plan

type Plan int

const (
	Unknown Plan = iota
	Trial
	Pro
	Unlimited
)

// FormLabel names the plan as on the website. "Unlimited" is a product name here and stays as
// it is, unlike the label of an upload limit.
func (qq Plan) FormLabel() string {
	if qq == Unlimited {
		return "Unlimited [plan]"
	}
	return qq.String()
}
