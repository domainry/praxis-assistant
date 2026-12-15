package recording

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type fieldText string

func (t fieldText) fits(limit int) bool {
	return utf8.ValidString(string(t)) && utf8.RuneCountInString(string(t)) <= limit
}

// Stored text may be empty, but cannot contain a NUL.
func (t fieldText) storable(limit int) bool {
	return t.fits(limit) && !strings.ContainsRune(string(t), 0)
}

func (t fieldText) nonBlank(limit int) bool {
	return strings.TrimSpace(string(t)) != "" && t.fits(limit)
}

func (t fieldText) validName(limit int) bool {
	return t != "" && t.storable(limit) && strings.IndexFunc(string(t), unicode.IsControl) == -1
}

func ValidateName(name string, limit int) bool {
	return fieldText(name).validName(limit)
}

type referenceID string

func (id referenceID) valid() bool {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"
	return len(id) > 0 && len(id) <= 160 && strings.Trim(string(id), alphabet) == ""
}

func (id referenceID) optional() bool {
	return id == "" || id.valid()
}

func ValidReference(id string) bool {
	return referenceID(id).valid()
}
