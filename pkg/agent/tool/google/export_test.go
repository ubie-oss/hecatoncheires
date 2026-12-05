package googletool

import "net/http"

// NewClientWithBaseURLForTest builds a Client whose Drive and Sheets requests
// all target the given base URL (typically a httptest server).
func NewClientWithBaseURLForTest(httpClient *http.Client, baseURL string, maxBytes int) Client {
	return &client{
		httpClient:    httpClient,
		driveBaseURL:  baseURL,
		sheetsBaseURL: baseURL,
		maxBytes:      maxBytes,
	}
}

// FileRefForTest is the parsed form of a `file` argument.
type FileRefForTest struct {
	ID     string
	GID    int64
	HasGID bool
}

// ParseFileRefForTest exposes the `file` argument parser.
func ParseFileRefForTest(raw string) (FileRefForTest, error) {
	ref, err := parseFileRef(raw)
	if err != nil {
		return FileRefForTest{}, err
	}
	return FileRefForTest{ID: ref.ID, GID: ref.GID, HasGID: ref.HasGID}, nil
}

// StripEmbeddedImagesForTest exposes the removal of inline image data from a
// Markdown export.
func StripEmbeddedImagesForTest(body []byte) []byte { return stripEmbeddedImages(body) }

// TruncateBytesForTest exposes the UTF-8-safe size cut.
func TruncateBytesForTest(body []byte, maxBytes int) (string, bool) {
	return truncateBytes(body, maxBytes)
}
