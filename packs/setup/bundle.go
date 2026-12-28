// Package setupbundle provides the reviewed setup catalog built into Forge.
package setupbundle

import "embed"

//go:embed managers.yaml recipes/*.yaml
var Files embed.FS
