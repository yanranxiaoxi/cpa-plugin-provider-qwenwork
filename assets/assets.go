// Package assets holds files shipped inside the plugin binary.
package assets

import (
	_ "embed"
	"encoding/base64"
)

//go:embed logo.png
var logo []byte

// LogoURL is the plugin icon as a data URL, so it renders without network access.
var LogoURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(logo)
