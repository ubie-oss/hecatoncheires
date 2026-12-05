package googletool

import (
	"regexp"
	"unicode/utf8"
)

// embeddedImagePattern matches the reference definitions Drive's Markdown
// export appends for every inline image: one line per image, holding the whole
// picture as a base64 data URI. They carry no text and are routinely larger
// than the rest of the document, so they are removed before the size limit is
// applied — otherwise a document with one screenshot would be reported as
// truncated with its prose intact.
var embeddedImagePattern = regexp.MustCompile(`(?m)^\[[^\]\n]+\]:\s*<data:image/[^>\n]*>[ \t]*\r?\n?`)

func stripEmbeddedImages(body []byte) []byte {
	return embeddedImagePattern.ReplaceAll(body, nil)
}

// truncateBytes cuts body to at most maxBytes without splitting a UTF-8
// sequence, and reports whether anything was cut.
func truncateBytes(body []byte, maxBytes int) (string, bool) {
	if len(body) <= maxBytes {
		return string(body), false
	}
	return string(trimPartialRune(body[:maxBytes])), true
}

// truncateText is truncateBytes for a string whose truncation need not be
// reported (diagnostic text).
func truncateText(s string, maxBytes int) string {
	out, _ := truncateBytes([]byte(s), maxBytes)
	return out
}

// trimPartialRune drops a UTF-8 sequence left incomplete at the end of b by a
// byte-offset cut. At most utf8.UTFMax-1 bytes can belong to such a sequence.
func trimPartialRune(b []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}
