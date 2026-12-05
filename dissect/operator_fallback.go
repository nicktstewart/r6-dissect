package dissect

import (
	"encoding/json"
	"strings"
	"unicode"
)

func operatorNameKey(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch r {
		case 'Ä', 'Á', 'À', 'Â', 'Ã', 'Å', 'Ā', 'Ă', 'Ą':
			r = 'A'
		case 'ä', 'á', 'à', 'â', 'ã', 'å', 'ā', 'ă', 'ą':
			r = 'a'
		case 'Ç', 'Ć', 'Ĉ', 'Ċ', 'Č':
			r = 'C'
		case 'ç', 'ć', 'ĉ', 'ċ', 'č':
			r = 'c'
		case 'É', 'È', 'Ê', 'Ë', 'Ē', 'Ĕ', 'Ė', 'Ę', 'Ě':
			r = 'E'
		case 'é', 'è', 'ê', 'ë', 'ē', 'ĕ', 'ė', 'ę', 'ě':
			r = 'e'
		case 'Í', 'Ì', 'Î', 'Ï', 'Ĩ', 'Ī', 'Ĭ', 'Į', 'İ':
			r = 'I'
		case 'í', 'ì', 'î', 'ï', 'ĩ', 'ī', 'ĭ', 'į', 'ı':
			r = 'i'
		case 'Ñ', 'Ń', 'Ņ', 'Ň':
			r = 'N'
		case 'ñ', 'ń', 'ņ', 'ň':
			r = 'n'
		case 'Ó', 'Ò', 'Ô', 'Õ', 'Ö', 'Ø', 'Ō', 'Ŏ', 'Ő':
			r = 'O'
		case 'ó', 'ò', 'ô', 'õ', 'ö', 'ø', 'ō', 'ŏ', 'ő':
			r = 'o'
		case 'Ú', 'Ù', 'Û', 'Ü', 'Ũ', 'Ū', 'Ŭ', 'Ů', 'Ű', 'Ų':
			r = 'U'
		case 'ú', 'ù', 'û', 'ü', 'ũ', 'ū', 'ŭ', 'ů', 'ű', 'ų':
			r = 'u'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

func operatorByDisplayName(name string) (Operator, bool) {
	key := operatorNameKey(name)
	if key == "" {
		return 0, false
	}
	for op, knownName := range _Operator_map {
		if operatorNameKey(knownName) == key {
			return op, true
		}
	}
	return 0, false
}

func resolveHeaderPlayerOperator(p Player) Operator {
	if p.Operator != 0 {
		return p.Operator
	}
	if op, ok := operatorByDisplayName(p.RoleName); ok {
		return op
	}
	return p.Operator
}

func (h *Header) resolveHeaderOperators() {
	for i := range h.Players {
		h.Players[i].Operator = resolveHeaderPlayerOperator(h.Players[i])
	}
}

// UnknownOperatorName is the name of an operator id that has no Operator constant yet.
// Add new operators as described in "Adding a new operator" in README.md.
const UnknownOperatorName = "Unknown"

// Name returns the operator's name, or UnknownOperatorName for an id without a constant.
func (i Operator) Name() string {
	if name, ok := _Operator_map[i]; ok {
		return name
	}
	return UnknownOperatorName
}

func (p Player) MarshalJSON() ([]byte, error) {
	type playerJSON struct {
		ID           uint64             `json:"id,omitempty"`
		ProfileID    string             `json:"profileID,omitempty"`
		Username     string             `json:"username"`
		TeamIndex    int                `json:"teamIndex"`
		Operator     stringerIntMarshal `json:"operator"`
		HeroName     int                `json:"heroName,omitempty"`
		Alliance     int                `json:"alliance"`
		RoleImage    int                `json:"roleImage,omitempty"`
		RoleName     string             `json:"roleName,omitempty"`
		RolePortrait int                `json:"rolePortrait,omitempty"`
		Spawn        string             `json:"spawn,omitempty"`
		Role         TeamRole           `json:"role,omitempty"`
		Loadout      *Loadout           `json:"loadout,omitempty"`
		ReplacedBy   string             `json:"replacedBy,omitempty"`
	}
	return json.Marshal(playerJSON{
		ID:        p.ID,
		ProfileID: p.ProfileID,
		Username:  p.Username,
		TeamIndex: p.TeamIndex,
		Operator: stringerIntMarshal{
			Name: p.Operator.Name(),
			ID:   int(p.Operator),
		},
		HeroName:     p.HeroName,
		Alliance:     p.Alliance,
		RoleImage:    p.RoleImage,
		RoleName:     p.RoleName,
		RolePortrait: p.RolePortrait,
		Spawn:        p.Spawn,
		Role:         p.Role,
		Loadout:      p.Loadout,
		ReplacedBy:   p.ReplacedBy,
	})
}
