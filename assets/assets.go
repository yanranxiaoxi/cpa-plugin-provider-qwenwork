// Package assets holds files shipped inside the plugin binary.
package assets

import (
	_ "embed"
	"encoding/base64"
)

var (
	//go:embed logo.png
	logo []byte
	//go:embed oauth.png
	oauth []byte
)

// LogoURL is the framed plugin icon; CPAMC fills its plugin tile with it.
var LogoURL = dataURL(logo)

// OAuthLogoURL is the frameless mark; CPAMC frames OAuth login icons itself.
var OAuthLogoURL = dataURL(oauth)

func dataURL(png []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}
