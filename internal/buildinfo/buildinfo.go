package buildinfo

import "fmt"

// These values are set by release builds with -ldflags -X.
var (
	Version = "development"
	Commit  = "unknown"
	Date    = "unknown"
)

func String() string {
	return fmt.Sprintf("forge %s (commit %s, date %s)", Version, Commit, Date)
}
