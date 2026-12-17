package lobby

// Country uses the original Worms 2 flag index, not an ISO code.
type Country struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// German frontend.exe 1.7.0.0: strings 391+id and flag strips 394/395
// agree on slots 2..49. The original lobby displays the Union Jack for
// session[8] == 1. Zero is the legacy default, not an explicit choice.
var countryNames = [...]string{
	1: "Großbritannien",
	2: "Argentinien", 3: "Australien", 4: "Österreich", 5: "Belgien",
	6: "Brasilien", 7: "Kanada", 8: "Kroatien", 9: "Bosnien",
	10: "Zypern", 11: "Tschechien", 12: "Dänemark", 13: "Finnland",
	14: "Frankreich", 15: "Georgien", 16: "Deutschland", 17: "Griechenland",
	18: "Hongkong", 19: "Ungarn", 20: "Island", 21: "Indien",
	22: "Indonesien", 23: "Iran", 24: "Irak", 25: "Irland",
	26: "Israel", 27: "Italien", 28: "Japan", 29: "Liechtenstein",
	30: "Luxemburg", 31: "Malaysia", 32: "Malta", 33: "Mexiko",
	34: "Marokko", 35: "Niederlande", 36: "Neuseeland", 37: "Norwegen",
	38: "Polen", 39: "Portugal", 40: "Puerto Rico", 41: "Rumänien",
	42: "Russland", 43: "Singapur", 44: "Südafrika", 45: "Spanien",
	46: "Schweden", 47: "Schweiz", 48: "Türkei", 49: "USA",
}

// Countries returns only explicit choices. The default has no country name.
func Countries() []Country {
	list := make([]Country, 0, len(countryNames)-1)
	for id, name := range countryNames {
		if name != "" {
			list = append(list, Country{ID: id, Name: name})
		}
	}
	return list
}

// CountryName leaves default, unknown and special flags unlabelled.
func CountryName(id int) string {
	if id < 0 || id >= len(countryNames) {
		return ""
	}
	return countryNames[id]
}

// ValidNation restricts outgoing choices. Incoming IDs remain opaque bytes.
func ValidNation(id int) bool {
	return id == 0 || CountryName(id) != ""
}
