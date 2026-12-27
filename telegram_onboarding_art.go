package main

// Original Nada onboarding illustrations, translated from the approved HTML concept.
import (
	"github.com/egoist/mygo/ui"
	"strconv"
	"strings"
	"sync"
)

var telegramOnboardingScenes = map[string]string{
	"welcome": `<g transform="translate(203 233) rotate(-13)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(260 117) rotate(12) scale(1.35)"><g><path d="M0 36 94 0 70 95 46 67 30 82 27 56Z" fill="#fff" /><path d="M27 56 94 0 46 67 30 82Z" fill="#c1d6ec" /><path d="M46 67 94 0 70 95Z" fill="#e6eff9" /></g>
</g><g transform="translate(91 113)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g><g transform="translate(345 350)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g><path d="M77 330c25 35 72 61 124 64" stroke="currentColor" opacity=".35" stroke-width="2" stroke-dasharray="5 8" fill="none" stroke-linecap="round"/>`,
	"credentials": `<g transform="translate(205 238) scale(.88)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(247 105) rotate(9)"><rect width="115" height="142" rx="23" fill="#f7f9fc"/><rect x="20" y="27" width="75" height="12" rx="6" fill="#c2d3e8"/><rect x="20" y="50" width="55" height="10" rx="5" fill="#c2d3e8"/><circle cx="57" cy="104" r="18" fill="#f3bb9e"/><path d="M57 98v16m0-15h3" fill="none" stroke="#273d55" stroke-width="3" stroke-linecap="round"/></g><g transform="translate(92 133)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g>`,
	"phone": `<g transform="translate(203 239) scale(.92)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(247 118) rotate(10)"><rect width="102" height="181" rx="24" fill="#f7f9fc"/><rect x="9" y="9" width="84" height="163" rx="17" fill="#c5d9ed"/><rect x="35" y="15" width="32" height="5" rx="3" fill="#223b58"/><circle cx="51" cy="87" r="30" fill="#fff"/><g transform="translate(35 72) scale(.31)"><g><path d="M0 36 94 0 70 95 46 67 30 82 27 56Z" fill="#fff" /><path d="M27 56 94 0 46 67 30 82Z" fill="#c1d6ec" /><path d="M46 67 94 0 70 95Z" fill="#e6eff9" /></g>
</g></g><g transform="translate(94 131)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g>`,
	"code": `<g transform="translate(203 235) scale(.9)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(147 112) rotate(-8)"><rect width="205" height="106" rx="24" fill="#f7f9fc"/><path d="m155 104 13 23 16-23" fill="#f7f9fc"/><rect x="24" y="22" width="75" height="9" rx="4.5" fill="#bccde2"/><g fill="#223b58"><circle r="6" cx="35" cy="68"/><circle r="6" cx="68" cy="68"/><circle r="6" cx="101" cy="68"/><circle r="6" cx="134" cy="68"/><circle r="6" cx="167" cy="68"/></g></g><g transform="translate(335 340)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g>`,
	"password": `<g transform="translate(204 232) scale(.91)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(225 114) rotate(11)"><path d="M28 60V39a37 37 0 0 1 74 0v21" fill="none" stroke="#f7f9fc" stroke-width="17" stroke-linecap="round"/><rect x="5" y="58" width="120" height="99" rx="27" fill="#f3bb9e"/><circle cx="65" cy="98" r="11" fill="#223b58"/><path d="M65 105v21" stroke="#223b58" stroke-width="8" stroke-linecap="round"/></g><g transform="translate(90 128)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g>`,
	"source": `<g transform="translate(198 241) scale(.92)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(230 115) rotate(10)"><path d="M0 23a18 18 0 0 1 18-18h45l16 18h66a18 18 0 0 1 18 18v90a18 18 0 0 1-18 18H18a18 18 0 0 1-18-18Z" fill="#f3bb9e"/><path d="M0 53a16 16 0 0 1 16-16h131a16 16 0 0 1 16 16v80a16 16 0 0 1-16 16H16a16 16 0 0 1-16-16Z" fill="#f8d1bc"/><path d="M85 69v45m0-36 27-7v32" fill="none" stroke="#223b58" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/><ellipse cx="73" cy="115" rx="15" ry="10" fill="#223b58"/><ellipse cx="100" cy="103" rx="15" ry="10" fill="#223b58"/></g><g transform="translate(94 118)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g>`,
	"done": `<g transform="translate(205 235) rotate(-10)"><g><circle r="119" fill="#18283b" /><circle r="108" fill="none" stroke="#344861" stroke-width="1.5" /><circle r="96" fill="none" stroke="#344861" /><circle r="86" fill="none" stroke="#344861" /><circle r="74" fill="none" stroke="#344861" /><circle r="53" fill="#f3bb9e" /><circle r="41" fill="none" stroke="#e49378" stroke-width="1.4" /><circle r="8" fill="#18283b" /><path d="M-90 -50A103 103 0 0 1 -30 -99" fill="none" stroke="#6c8298" stroke-width="2.5" stroke-linecap="round" /></g>
</g><g transform="translate(303 138)"><circle r="56" fill="#b5d8bf"/><path d="m-24 0 16 16 33-35" fill="none" stroke="#244f3b" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"/></g><g transform="translate(98 111)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g><g transform="translate(348 347)"><g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M0 -9V9M-9 0H9" /></g></g>`,
}

var telegramIllustrations = struct {
	sync.Mutex
	entries map[string][2]*ui.SVG
}{entries: make(map[string][2]*ui.SVG)}

func telegramOnboardingIllustration(key string, dark bool) *ui.SVG {
	telegramIllustrations.Lock()
	defer telegramIllustrations.Unlock()
	i := 0
	if dark {
		i = 1
	}
	images := telegramIllustrations.entries[key]
	if images[i] != nil {
		return images[i]
	}
	palette := [][3]string{{"#dbe9f8", "#c5d9ed", "#223b58"}, {"#273d55", "#36526e", "#deebff"}}[i]
	var base strings.Builder
	base.Grow(28000)
	base.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 440 470"><rect width="440" height="470" rx="32" fill="BG"/><g opacity=".12" fill="INK">`)
	for y := 12; y < 470; y += 19 {
		for x := 12; x < 440; x += 19 {
			base.WriteString(`<circle cx="` + strconv.Itoa(x) + `" cy="` + strconv.Itoa(y) + `" r="1.1"/>`)
		}
	}
	base.WriteString(`</g><circle cx="219" cy="228" r="182" fill="none" stroke="INK" opacity=".11"/><circle cx="219" cy="228" r="160" fill="WASH" opacity=".65"/>` + telegramOnboardingScenes[key] + `</svg>`)
	svg := strings.NewReplacer("BG", palette[0], "WASH", palette[1], "INK", palette[2], "currentColor", palette[2]).Replace(base.String())
	images[i] = ui.MustParseSVG([]byte(svg))
	telegramIllustrations.entries[key] = images
	return images[i]
}
