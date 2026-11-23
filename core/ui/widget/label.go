package widget

type LabelType string

const (
	LabelTypeSm = "label-sm"
	LabelTypeMd = "label-md"
	LabelTypeLg = "label-lg"
)

type Label struct {
	Widget[Label]
	Type LabelType
	Text *Text
	For  string
}

func NewLabel(typex LabelType, text *Text) *Label {
	return &Label{
		Text: text,
		Type: typex,
	}
}

func NewLabelFor(typex LabelType, forx string, text *Text) *Label {
	return &Label{
		Text: text,
		Type: typex,
		For:  forx,
	}
}

func (qq *Label) SetFor(forx string) *Label {
	qq.For = forx
	return qq
}
