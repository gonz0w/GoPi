package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
)

var nodeTypes = map[string]struct{}{
	"project":              {},
	"brief":                {},
	"research_report":      {},
	"milestone":            {},
	"phase":                {},
	"task":                 {},
	"acceptance_criterion": {},
	"claim":                {},
	"attempt":              {},
	"evidence":             {},
	"verification_result":  {},
	"decision":             {},
	"file":                 {},
	"symbol":               {},
	"module":               {},
	"reference":            {},
	"package":              {},
}

var predicates = map[string]struct{}{
	"calls":         {},
	"imports":       {},
	"contains":      {},
	"in_package":    {},
	"part_of":       {},
	"depends_on":    {},
	"has_brief":     {},
	"records":       {},
	"has_criterion": {},
	"claims":        {},
	"attempted":     {},
	"on_attempt":    {},
	"supports":      {},
	"about_task":    {},
	"uri_file":      {},
	"verifies":      {},
	"decides":       {},
}

func AllowedType(typ string) bool {
	_, ok := nodeTypes[typ]
	return ok
}

func AllowedPredicate(p string) bool {
	_, ok := predicates[p]
	return ok
}

func NodeID(typ, id string) string {
	return typ + ":" + id
}

func TripleID(s, p, o string) string {
	sum := sha256.Sum256([]byte(s + "\x00" + p + "\x00" + o))
	return hex.EncodeToString(sum[:16])
}
