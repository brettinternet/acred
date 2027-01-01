package tui

import (
	"fmt"
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// style is a value-typed set of SGR attributes. Rendering builds a fresh
// sequence every time, so derived styles never share state.
type style struct {
	fg, bg               color.Color
	bold, faint, reverse bool
}

func (s style) render(text string) string {
	if text == "" {
		return ""
	}
	var sgr ansi.Style
	if s.bold {
		sgr = sgr.Bold()
	}
	if s.faint {
		sgr = sgr.Faint()
	}
	if s.reverse {
		sgr = sgr.Reverse(true)
	}
	if s.fg != nil {
		sgr = sgr.ForegroundColor(s.fg)
	}
	if s.bg != nil {
		sgr = sgr.BackgroundColor(s.bg)
	}
	return sgr.Styled(text)
}

// over lays s on top of a row fill: s keeps its own colors and attributes and
// inherits the fill's background and emphasis.
func (s style) over(fill style) style {
	if s.bg == nil {
		s.bg = fill.bg
	}
	s.bold = s.bold || fill.bold
	if fill.reverse {
		s.reverse, s.fg, s.bg = true, nil, nil
	}
	return s
}

// span is one run of display text in a single style. Text is escaped when it is
// rendered, so spans may carry text from accounts, pages, and errors.
type span struct {
	text  string
	style style
}

func spansWidth(spans []span) int {
	width := 0
	for _, part := range spans {
		width += ansi.StringWidth(displayText(part.text))
	}
	return width
}

// clipSpans renders spans in at most width cells, ending overlong text in an
// ellipsis, and returns the rendered string with the cells it uses.
func clipSpans(spans []span, width int, fill style) (string, int) {
	if width <= 0 {
		return "", 0
	}
	var out strings.Builder
	used := 0
	for i, part := range spans {
		text := displayText(part.text)
		textWidth := ansi.StringWidth(text)
		if used+textWidth > width {
			cut := ansi.Truncate(text, width-used, "…")
			out.WriteString(part.style.over(fill).render(cut))
			// A wide character that does not fit leaves a cell for the caller to pad.
			return out.String(), used + ansi.StringWidth(cut)
		}
		if i < len(spans)-1 && used+textWidth == width && spansWidth(spans[i+1:]) > 0 {
			// More text follows a span that fills the line: show the cut.
			cut := ansi.Truncate(text, textWidth-1, "") + "…"
			out.WriteString(part.style.over(fill).render(cut))
			return out.String(), used + ansi.StringWidth(cut)
		}
		out.WriteString(part.style.over(fill).render(text))
		used += textWidth
	}
	return out.String(), used
}

// fitSpans renders spans in exactly width cells. Overlong text ends in an
// ellipsis; short text is padded with the fill, whose background extends under
// every span.
func fitSpans(spans []span, width int, fill style) string {
	text, used := clipSpans(spans, width, fill)
	if used >= width {
		return text
	}
	return text + fill.render(strings.Repeat(" ", width-used))
}

// cutMiddle fits text in width cells by cutting from its middle.
func cutMiddle(text string, width int) string {
	textWidth := ansi.StringWidth(text)
	if textWidth <= width {
		return text
	}
	left := (width - 1) / 2
	return ansi.Truncate(text, left, "") + "…" + ansi.TruncateLeft(text, textWidth-(width-1-left), "")
}

// truncateLeft fits text in width cells by cutting from the left, which keeps
// the end of what is being typed.
func truncateLeft(text string, width int) string {
	textWidth := ansi.StringWidth(text)
	switch {
	case textWidth <= width:
		return text
	case width < 1:
		return ""
	}
	return "…" + ansi.TruncateLeft(text, textWidth-width+1, "")
}

// justify places right-hand spans at the end of a width-cell line. When both
// sides do not fit, the right side wins only if it leaves the left readable.
func justify(width int, fill style, left, right []span) string {
	leftWidth, rightWidth := spansWidth(left), spansWidth(right)
	if rightWidth == 0 || rightWidth+2 > width/2 && leftWidth+rightWidth+2 > width {
		return fitSpans(left, width, fill)
	}
	gap := max(2, width-leftWidth-rightWidth)
	leftRoom := width - rightWidth - gap
	if leftWidth > leftRoom {
		leftWidth = leftRoom
	}
	return fitSpans(left, leftWidth, fill) + fill.render(strings.Repeat(" ", width-leftWidth-rightWidth)) + fitSpans(right, rightWidth, fill)
}

// palette holds the semantic colors for one background brightness. Values
// come from GitHub Primer's accessible light and dark scales; Bubble Tea
// downsamples them for 256- and 16-color terminals.
type palette struct {
	background, accent, success, failure, warning, muted, faint color.Color
}

var (
	darkPalette = palette{
		background: hex(0x0d1117), accent: hex(0xe3b341),
		success: hex(0x3fb950), failure: hex(0xf85149), warning: hex(0xdb6d28),
		muted: hex(0x8b949e), faint: hex(0x6e7681),
	}
	lightPalette = palette{
		background: hex(0xffffff), accent: hex(0x9a6700),
		success: hex(0x1a7f37), failure: hex(0xcf222e), warning: hex(0xbc4c00),
		muted: hex(0x59636e), faint: hex(0x818b98),
	}
)

// theme maps semantic roles to styles. Monochrome terminals (NO_COLOR or
// TERM=dumb) keep the hierarchy with bold, faint, and reverse.
type theme struct {
	mono                               bool
	text, strong, muted, faint, accent style
	key, success, failure, warning     style
	selected, marker                   style
}

func newTheme(profile colorprofile.Profile, dark bool, background color.Color) theme {
	if profile != colorprofile.Unknown && profile <= colorprofile.ASCII {
		return theme{
			mono:   true,
			strong: style{bold: true}, muted: style{faint: true}, faint: style{faint: true},
			accent: style{bold: true}, key: style{bold: true},
			failure: style{bold: true}, warning: style{bold: true},
			selected: style{reverse: true}, marker: style{bold: true},
		}
	}
	colors := darkPalette
	if !dark {
		colors = lightPalette
	}
	if background == nil {
		background = colors.background
	}
	// Tint the actual terminal background so the selection stays subtle on
	// any theme while remaining visible.
	tint := 0.16
	if !dark {
		tint = 0.12
	}
	selected := style{bg: mix(background, colors.accent, tint)}
	if profile == colorprofile.ANSI {
		// Sixteen-color palettes would round a subtle tint to the background.
		selected = style{reverse: true}
	}
	return theme{
		strong:   style{bold: true},
		muted:    style{fg: colors.muted},
		faint:    style{fg: colors.faint},
		accent:   style{fg: colors.accent},
		key:      style{fg: colors.accent, bold: true},
		success:  style{fg: colors.success},
		failure:  style{fg: colors.failure},
		warning:  style{fg: colors.warning},
		selected: selected,
		marker:   style{fg: colors.accent},
	}
}

func hex(value uint32) color.Color {
	return color.RGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 0xff}
}

// mix linearly blends two colors in sRGB; t=0 returns a and t=1 returns b.
func mix(a, b color.Color, t float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	blend := func(x, y uint32) uint8 {
		return uint8((float64(x>>8)*(1-t) + float64(y>>8)*t) + 0.5)
	}
	return color.RGBA{R: blend(ar, br), G: blend(ag, bg), B: blend(ab, bb), A: 0xff}
}

// hidden reports whether r, drawn as it is, would not be seen as what it is:
// a control or invisible format character, or one that has no glyph.
func hidden(r rune) bool { return !unicode.IsGraphic(r) || r == utf8.RuneError }

// displayText escapes hidden characters so untrusted text cannot move the
// cursor, change modes, break the layout, or pose as something else.
func displayText(value string) string {
	if utf8.ValidString(value) && !strings.ContainsFunc(value, hidden) {
		return value
	}
	var output strings.Builder
	for _, r := range value {
		switch {
		case !hidden(r):
			output.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&output, "\\x%02x", r)
		case r <= 0xffff:
			fmt.Fprintf(&output, "\\u%04x", r)
		default:
			fmt.Fprintf(&output, "\\U%08x", r)
		}
	}
	return output.String()
}
