package world

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TravelSite is a server-selected settlement for spoken travel spells.
type TravelSite struct {
	Name     string
	Position Vec3
}

func ValidTravelSites(sites []TravelSite) bool {
	if len(sites) > 6 {
		return false
	}
	for i, s := range sites {
		if s.Name == "" || len(s.Name) > 48 || !utf8.ValidString(s.Name) || strings.TrimSpace(s.Name) != s.Name || strings.IndexFunc(s.Name, unicode.IsControl) >= 0 || ValidatePosition(s.Position) != nil {
			return false
		}
		for _, prev := range sites[:i] {
			if strings.EqualFold(s.Name, prev.Name) || s.Position == prev.Position {
				return false
			}
		}
	}
	return true
}
