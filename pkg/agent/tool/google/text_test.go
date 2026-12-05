package googletool_test

import (
	"testing"

	"github.com/m-mizutani/gt"
	googletool "github.com/m-mizutani/hecatoncheires/pkg/agent/tool/google"
)

func TestStripEmbeddedImages(t *testing.T) {
	t.Run("removes image reference definitions and keeps the prose", func(t *testing.T) {
		in := "# Title\n\n![][image1]\n\nBody text.\n\n" +
			"[image1]: <data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJ>\n" +
			"[image2]: <data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD>\n"
		got := googletool.StripEmbeddedImagesForTest([]byte(in))
		gt.String(t, string(got)).Equal("# Title\n\n![][image1]\n\nBody text.\n\n")
	})

	t.Run("keeps ordinary link reference definitions", func(t *testing.T) {
		in := "See [the spec][spec].\n\n[spec]: https://example.com/spec\n"
		got := googletool.StripEmbeddedImagesForTest([]byte(in))
		gt.String(t, string(got)).Equal(in)
	})
}

func TestTruncateBytes(t *testing.T) {
	testCases := []struct {
		name          string
		in            string
		maxBytes      int
		want          string
		wantTruncated bool
	}{
		{name: "shorter than the limit", in: "hello", maxBytes: 10, want: "hello"},
		{name: "exactly the limit", in: "hello", maxBytes: 5, want: "hello"},
		{name: "cut on an ASCII boundary", in: "hello world", maxBytes: 5, want: "hello", wantTruncated: true},
		// "あ" is 3 bytes; a cut at 4 or 5 lands inside the second rune.
		{name: "cut inside a multi-byte rune drops the partial rune", in: "あいう", maxBytes: 4, want: "あ", wantTruncated: true},
		{name: "cut one byte short of a rune boundary", in: "あいう", maxBytes: 5, want: "あ", wantTruncated: true},
		{name: "cut on a multi-byte rune boundary", in: "あいう", maxBytes: 6, want: "あい", wantTruncated: true},
		{name: "limit smaller than the first rune", in: "あいう", maxBytes: 2, want: "", wantTruncated: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, truncated := googletool.TruncateBytesForTest([]byte(tc.in), tc.maxBytes)
			gt.String(t, got).Equal(tc.want)
			gt.Value(t, truncated).Equal(tc.wantTruncated)
		})
	}
}
