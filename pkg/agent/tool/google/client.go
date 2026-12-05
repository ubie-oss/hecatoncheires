package googletool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/m-mizutani/goerr/v2"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/errutil"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/safe"
)

// ScopeDriveReadonly is the single OAuth scope the tools need. Drive's
// files.get / files.export accept it, and so do the Sheets API read endpoints,
// so one read-only scope covers Docs, Sheets and Slides alike.
const ScopeDriveReadonly = "https://www.googleapis.com/auth/drive.readonly"

// MIME types Drive reports for the three Google editors' native files.
const (
	mimeDocument     = "application/vnd.google-apps.document"
	mimeSpreadsheet  = "application/vnd.google-apps.spreadsheet"
	mimePresentation = "application/vnd.google-apps.presentation"
)

// Export formats requested from Drive's files.export.
const (
	exportMarkdown  = "text/markdown"
	exportPlainText = "text/plain"
)

// requestTimeout caps every Google API request. The HTTP client is supplied by
// the caller (it carries the credentials) and has no timeout of its own, so
// without this a stalled response would hold a tool call open indefinitely.
const requestTimeout = 30 * time.Second

// responseReadLimit bounds how much of a successful response is read into
// memory. It is Drive's own ceiling for files.export (10 MB), applied to the
// Sheets responses as well so that no endpoint is read without a bound. It is
// not the limit on what reaches the model — that is Client's maxBytes, applied
// after the body has been decoded.
const responseReadLimit = 10 << 20

// errorBodyLimit bounds how much of a non-2xx body is read for diagnostics.
const errorBodyLimit = 4096

// apiErrorDetailLimit bounds how much of Google's explanation is repeated in
// the error message.
const apiErrorDetailLimit = 512

// Client provides agent-tool-scoped read access to Google Drive files. Every
// method is read-only.
type Client interface {
	// GetFile retrieves a file's metadata from Drive.
	GetFile(ctx context.Context, fileID string) (*File, error)

	// Export renders a Google editor file to the given MIME type via Drive's
	// files.export and returns the raw body.
	Export(ctx context.Context, fileID, mimeType string) ([]byte, error)

	// GetSpreadsheet retrieves a spreadsheet's title and the list of its sheets.
	GetSpreadsheet(ctx context.Context, spreadsheetID string) (*Spreadsheet, error)

	// GetValues retrieves the formatted cell values of one A1 range.
	GetValues(ctx context.Context, spreadsheetID, a1Range string) (*Values, error)

	// MaxBytes is the upper bound on the text a tool may return to the model.
	MaxBytes() int
}

// File is the subset of Drive file metadata the tools use.
type File struct {
	ID           string
	Name         string
	MimeType     string
	ModifiedTime string
	WebViewLink  string
}

// Spreadsheet is a spreadsheet's title and its sheets, in tab order.
type Spreadsheet struct {
	ID     string
	Title  string
	URL    string
	Sheets []Sheet
}

// Sheet is one tab of a spreadsheet.
type Sheet struct {
	ID      int64
	Title   string
	Rows    int
	Columns int
}

// Values is the result of reading one range.
type Values struct {
	// Range is the range Google actually answered for, in A1 notation.
	Range string
	Rows  [][]string
}

type client struct {
	httpClient    *http.Client
	driveBaseURL  string
	sheetsBaseURL string
	maxBytes      int
}

// NewClient constructs a Client. httpClient must already authenticate its
// requests with ScopeDriveReadonly (see pkg/cli/config.GoogleWorkspace).
// maxBytes bounds the text a single tool call returns to the model and must be
// positive; the caller owns the value so no default hides in this package.
func NewClient(httpClient *http.Client, maxBytes int) (Client, error) {
	if httpClient == nil {
		return nil, goerr.New("google http client is required")
	}
	if maxBytes <= 0 {
		return nil, goerr.New("google max bytes must be positive", goerr.V("max_bytes", maxBytes))
	}
	return &client{
		httpClient:    httpClient,
		driveBaseURL:  "https://www.googleapis.com",
		sheetsBaseURL: "https://sheets.googleapis.com",
		maxBytes:      maxBytes,
	}, nil
}

func (c *client) MaxBytes() int { return c.maxBytes }

type driveFileResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	ModifiedTime string `json:"modifiedTime"`
	WebViewLink  string `json:"webViewLink"`
}

func (c *client) GetFile(ctx context.Context, fileID string) (*File, error) {
	q := url.Values{}
	q.Set("fields", "id,name,mimeType,modifiedTime,webViewLink")
	q.Set("supportsAllDrives", "true")
	endpoint := c.driveBaseURL + "/drive/v3/files/" + url.PathEscape(fileID) + "?" + q.Encode()

	body, err := c.get(ctx, "drive files.get", endpoint)
	if err != nil {
		return nil, err
	}
	var decoded driveFileResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, goerr.Wrap(err, "failed to decode drive file metadata", goerr.V("file_id", fileID))
	}
	return &File{
		ID:           decoded.ID,
		Name:         decoded.Name,
		MimeType:     decoded.MimeType,
		ModifiedTime: decoded.ModifiedTime,
		WebViewLink:  decoded.WebViewLink,
	}, nil
}

func (c *client) Export(ctx context.Context, fileID, mimeType string) ([]byte, error) {
	q := url.Values{}
	q.Set("mimeType", mimeType)
	endpoint := c.driveBaseURL + "/drive/v3/files/" + url.PathEscape(fileID) + "/export?" + q.Encode()
	return c.get(ctx, "drive files.export", endpoint)
}

type spreadsheetResponse struct {
	SpreadsheetID  string `json:"spreadsheetId"`
	SpreadsheetURL string `json:"spreadsheetUrl"`
	Properties     struct {
		Title string `json:"title"`
	} `json:"properties"`
	Sheets []struct {
		Properties struct {
			SheetID        int64  `json:"sheetId"`
			Title          string `json:"title"`
			GridProperties struct {
				RowCount    int `json:"rowCount"`
				ColumnCount int `json:"columnCount"`
			} `json:"gridProperties"`
		} `json:"properties"`
	} `json:"sheets"`
}

func (c *client) GetSpreadsheet(ctx context.Context, spreadsheetID string) (*Spreadsheet, error) {
	q := url.Values{}
	q.Set("fields", "spreadsheetId,spreadsheetUrl,properties.title,sheets.properties(sheetId,title,gridProperties(rowCount,columnCount))")
	endpoint := c.sheetsBaseURL + "/v4/spreadsheets/" + url.PathEscape(spreadsheetID) + "?" + q.Encode()

	body, err := c.get(ctx, "sheets spreadsheets.get", endpoint)
	if err != nil {
		return nil, err
	}
	var decoded spreadsheetResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, goerr.Wrap(err, "failed to decode spreadsheet", goerr.V("spreadsheet_id", spreadsheetID))
	}

	out := &Spreadsheet{
		ID:     decoded.SpreadsheetID,
		Title:  decoded.Properties.Title,
		URL:    decoded.SpreadsheetURL,
		Sheets: make([]Sheet, 0, len(decoded.Sheets)),
	}
	for _, s := range decoded.Sheets {
		out.Sheets = append(out.Sheets, Sheet{
			ID:      s.Properties.SheetID,
			Title:   s.Properties.Title,
			Rows:    s.Properties.GridProperties.RowCount,
			Columns: s.Properties.GridProperties.ColumnCount,
		})
	}
	return out, nil
}

type valuesResponse struct {
	Range  string  `json:"range"`
	Values [][]any `json:"values"`
}

func (c *client) GetValues(ctx context.Context, spreadsheetID, a1Range string) (*Values, error) {
	q := url.Values{}
	q.Set("majorDimension", "ROWS")
	q.Set("valueRenderOption", "FORMATTED_VALUE")
	endpoint := c.sheetsBaseURL + "/v4/spreadsheets/" + url.PathEscape(spreadsheetID) +
		"/values/" + url.PathEscape(a1Range) + "?" + q.Encode()

	body, err := c.get(ctx, "sheets values.get", endpoint)
	if err != nil {
		return nil, err
	}
	var decoded valuesResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, goerr.Wrap(err, "failed to decode sheet values",
			goerr.V("spreadsheet_id", spreadsheetID), goerr.V("range", a1Range))
	}

	rows := make([][]string, 0, len(decoded.Values))
	for _, raw := range decoded.Values {
		row := make([]string, 0, len(raw))
		for _, cell := range raw {
			row = append(row, cellText(cell))
		}
		rows = append(rows, row)
	}
	return &Values{Range: decoded.Range, Rows: rows}, nil
}

// cellText renders one cell. FORMATTED_VALUE answers with strings, but the
// field is typed as a JSON value, so anything else is rendered rather than
// failing the whole read on one unexpected cell.
func cellText(v any) string {
	switch c := v.(type) {
	case nil:
		return ""
	case string:
		return c
	default:
		return fmt.Sprint(c)
	}
}

// get sends one GET and returns the body of a 2xx response, read up to
// responseReadLimit. A body past that limit is refused rather than cut: a
// truncated JSON document cannot be decoded, and the caller can ask for less.
func (c *client) get(ctx context.Context, endpoint, rawURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to build google request", goerr.V("endpoint", endpoint))
	}
	req.Header.Set("Accept", "application/json, text/markdown, text/plain")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to call google api", goerr.V("endpoint", endpoint))
	}
	defer safe.Close(ctx, resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, newAPIError(ctx, endpoint, resp)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, responseReadLimit+1))
	if err != nil {
		return nil, goerr.Wrap(err, "failed to read google api response", goerr.V("endpoint", endpoint))
	}
	if len(body) > responseReadLimit {
		// Benign: the file or range was chosen by the model, and the remedy is
		// the model's too (a narrower range), not an operator's.
		return nil, goerr.New("google api response exceeds the read limit; request a smaller range",
			goerr.V("endpoint", endpoint), goerr.V("limit_bytes", responseReadLimit),
			goerr.T(errutil.TagBenign))
	}
	return body, nil
}

// googleErrorBody is the error payload Google APIs return on a non-2xx response.
type googleErrorBody struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

// newAPIError reports a non-2xx Google response. The status is put in the
// message so it stands on its own for a consumer that renders only err.Error().
//
// The goerr values are shown to the calling agent as well (a failed tool call's
// values are rendered into its function response), so nothing is attached here
// that the model must not see.
//
// A 404 is tagged benign. Drive answers 404 for every file the credentials
// cannot see, and the ids reaching these endpoints come from the model or from
// a link a user pasted — an unshared file is the normal case, not an operator's
// defect. Every other status stays reportable: 401/403 name a credential or
// API-enablement problem an operator must fix, and 5xx names Google being down.
func newAPIError(ctx context.Context, endpoint string, resp *http.Response) error {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))
	if err != nil {
		errutil.Handle(ctx, goerr.Wrap(err, "failed to read google error body"),
			"failed to read google error body")
		raw = nil
	}
	body := string(raw)

	var decoded googleErrorBody
	if err := json.Unmarshal(raw, &decoded); err != nil {
		// Not reported: a non-JSON body is a normal shape for an error served by
		// a proxy in front of Google, and the raw prefix below carries it.
		decoded = googleErrorBody{}
	}

	msg := fmt.Sprintf("google %s returned HTTP %d", endpoint, resp.StatusCode)
	if decoded.Error.Status != "" {
		msg += " (" + decoded.Error.Status + ")"
	}
	detail := decoded.Error.Message
	if detail == "" {
		detail = body
	}
	if detail != "" {
		msg += ": " + truncateText(detail, apiErrorDetailLimit)
	}

	opts := []goerr.Option{
		goerr.V("endpoint", endpoint),
		goerr.V("status", resp.StatusCode),
		goerr.V("body", body),
	}
	if resp.StatusCode == http.StatusNotFound {
		msg += ". The file does not exist or is not shared with the account these tools run as; ask the user to share it with that account."
		opts = append(opts, goerr.T(errutil.TagBenign))
	}
	return goerr.New(msg, opts...)
}
