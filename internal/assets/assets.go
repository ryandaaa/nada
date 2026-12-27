package assets

import (
	"embed"
	"github.com/egoist/mygo/ui"
)

//go:embed fonts/Onest-Regular.ttf
var regular []byte

//go:embed fonts/Onest-Bold.ttf
var bold []byte

func RegisterFonts() {
	for name, data := range map[string][]byte{"Onest": regular, "Onest Bold": bold} {
		if err := ui.RegisterFont(data, name); err != nil {
			panic(err)
		}
	}
}

//go:embed wordmark.svg
var lettering []byte

//go:embed monogram.svg
var initial []byte
var Wordmark = ui.MustParseSVG(lettering)
var Monogram = ui.MustParseSVG(initial)

//go:embed sleeves/*.jpg
var Photos embed.FS
