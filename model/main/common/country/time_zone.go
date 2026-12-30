package country

// DefaultTimeZone uses the capital's time zone when the country spans several zones.
func (qq Country) DefaultTimeZone() string {
	switch qq {
	case Austria:
		return "Europe/Vienna"
	case Belgium:
		return "Europe/Brussels"
	case Bulgaria:
		return "Europe/Sofia"
	case Croatia:
		return "Europe/Zagreb"
	case Cyprus:
		return "Asia/Nicosia"
	case CzechRepublic:
		return "Europe/Prague"
	case Denmark:
		return "Europe/Copenhagen"
	case Estonia:
		return "Europe/Tallinn"
	case Finland:
		return "Europe/Helsinki"
	case France:
		return "Europe/Paris"
	case Germany:
		return "Europe/Berlin"
	case Greece:
		return "Europe/Athens"
	case Hungary:
		return "Europe/Budapest"
	case Iceland:
		return "Atlantic/Reykjavik"
	case Ireland:
		return "Europe/Dublin"
	case Italy:
		return "Europe/Rome"
	case Latvia:
		return "Europe/Riga"
	case Liechtenstein:
		return "Europe/Vaduz"
	case Lithuania:
		return "Europe/Vilnius"
	case Luxembourg:
		return "Europe/Luxembourg"
	case Malta:
		return "Europe/Malta"
	case Netherlands:
		return "Europe/Amsterdam"
	case Norway:
		return "Europe/Oslo"
	case Poland:
		return "Europe/Warsaw"
	case Portugal:
		return "Europe/Lisbon"
	case Romania:
		return "Europe/Bucharest"
	case Slovakia:
		return "Europe/Bratislava"
	case Slovenia:
		return "Europe/Ljubljana"
	case Spain:
		return "Europe/Madrid"
	case Sweden:
		return "Europe/Stockholm"
	case Switzerland:
		return "Europe/Zurich"
	default:
		return "UTC"
	}
}
