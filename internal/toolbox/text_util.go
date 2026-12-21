package toolbox

import (
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
	"github.com/siongui/gojianfan"
)

// ToPinyin converts Chinese characters to Pinyin while preserving ASCII letters/digits cleanly.
// Supported styles: "normal" (default), "first_letter", "tone".
func ToPinyin(input, style, sep string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	args := pinyin.NewArgs()
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "first_letter", "first", "initials":
		args.Style = pinyin.FirstLetter
	case "tone":
		args.Style = pinyin.Tone
	default:
		args.Style = pinyin.Normal
	}

	var b strings.Builder
	var asciiBuf strings.Builder
	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		if b.Len() > 0 && sep != "" {
			b.WriteString(sep)
		}
		b.WriteString(asciiBuf.String())
		asciiBuf.Reset()
	}

	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			flushASCII()
			syllables := pinyin.SinglePinyin(r, args)
			token := ""
			if len(syllables) > 0 {
				token = syllables[0]
			}
			if token == "" {
				continue
			}
			if b.Len() > 0 && sep != "" {
				b.WriteString(sep)
			}
			b.WriteString(token)
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			asciiBuf.WriteRune(r)
		} else {
			flushASCII()
		}
	}
	flushASCII()
	return b.String()
}

// ConvertChinese converts between Traditional and Simplified Chinese using an embedded zero-file table.
func ConvertChinese(input, mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "s2t":
		return gojianfan.S2T(input)
	default:
		return gojianfan.T2S(input)
	}
}
