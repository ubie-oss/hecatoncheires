package googletool_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/m-mizutani/goerr/v2"
	"github.com/m-mizutani/gt"
	googletool "github.com/m-mizutani/hecatoncheires/pkg/agent/tool/google"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/errutil"
)

func newTestClient(t *testing.T, handler http.Handler) googletool.Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return googletool.NewClientWithBaseURLForTest(srv.Client(), srv.URL, 1024)
}

func TestNewClient(t *testing.T) {
	t.Run("returns error when http client is nil", func(t *testing.T) {
		_, err := googletool.NewClient(nil, 1024)
		gt.Value(t, err).NotNil()
	})

	t.Run("returns error when max bytes is not positive", func(t *testing.T) {
		_, err := googletool.NewClient(http.DefaultClient, 0)
		gt.Value(t, err).NotNil()
	})

	t.Run("creates client that reports its max bytes", func(t *testing.T) {
		c, err := googletool.NewClient(http.DefaultClient, 2048)
		gt.NoError(t, err).Required()
		gt.Number(t, c.MaxBytes()).Equal(2048)
	})
}

func TestGetFile(t *testing.T) {
	t.Run("requests metadata and decodes it", func(t *testing.T) {
		var gotMethod, gotPath, gotFields, gotAllDrives string
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotFields = r.URL.Query().Get("fields")
			gotAllDrives = r.URL.Query().Get("supportsAllDrives")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id": "file-0001",
				"name": "Design Review",
				"mimeType": "application/vnd.google-apps.document",
				"modifiedTime": "2026-11-01T09:30:00Z",
				"webViewLink": "https://docs.google.com/document/d/file-0001/edit"
			}`))
		}))

		got, err := c.GetFile(context.Background(), "file-0001")
		gt.NoError(t, err).Required()

		gt.String(t, gotMethod).Equal(http.MethodGet)
		gt.String(t, gotPath).Equal("/drive/v3/files/file-0001")
		gt.String(t, gotFields).Equal("id,name,mimeType,modifiedTime,webViewLink")
		gt.String(t, gotAllDrives).Equal("true")

		gt.Value(t, *got).Equal(googletool.File{
			ID:           "file-0001",
			Name:         "Design Review",
			MimeType:     "application/vnd.google-apps.document",
			ModifiedTime: "2026-11-01T09:30:00Z",
			WebViewLink:  "https://docs.google.com/document/d/file-0001/edit",
		})
	})

	t.Run("404 is benign and tells how to fix it", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"File not found: file-0001.","status":"NOT_FOUND"}}`))
		}))

		_, err := c.GetFile(context.Background(), "file-0001")
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.String(t, err.Error()).Contains("HTTP 404")
		gt.String(t, err.Error()).Contains("NOT_FOUND")
		gt.String(t, err.Error()).Contains("File not found: file-0001.")
		gt.String(t, err.Error()).Contains("not shared with the account")
	})

	t.Run("403 stays reportable", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Google Drive API has not been used in project 1 before or it is disabled.","status":"PERMISSION_DENIED"}}`))
		}))

		_, err := c.GetFile(context.Background(), "file-0001")
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).False()
		gt.String(t, err.Error()).Contains("HTTP 403")
		gt.String(t, err.Error()).Contains("PERMISSION_DENIED")
	})

	t.Run("non-JSON error body is carried in the message", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream unavailable"))
		}))

		_, err := c.GetFile(context.Background(), "file-0001")
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).False()
		gt.String(t, err.Error()).Contains("HTTP 502")
		gt.String(t, err.Error()).Contains("upstream unavailable")
	})

	t.Run("undecodable success body is an error", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not json"))
		}))

		_, err := c.GetFile(context.Background(), "file-0001")
		gt.Value(t, err).NotNil()
	})
}

func TestExport(t *testing.T) {
	var gotPath, gotMime string
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMime = r.URL.Query().Get("mimeType")
		w.Header().Set("Content-Type", "text/markdown")
		_, _ = w.Write([]byte("# Title\n\nBody\n"))
	}))

	got, err := c.Export(context.Background(), "file-0001", "text/markdown")
	gt.NoError(t, err).Required()
	gt.String(t, gotPath).Equal("/drive/v3/files/file-0001/export")
	gt.String(t, gotMime).Equal("text/markdown")
	gt.String(t, string(got)).Equal("# Title\n\nBody\n")
}

func TestGetSpreadsheet(t *testing.T) {
	var gotPath, gotFields string
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotFields = r.URL.Query().Get("fields")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"spreadsheetId": "sheet-0001",
			"spreadsheetUrl": "https://docs.google.com/spreadsheets/d/sheet-0001/edit",
			"properties": {"title": "Budget"},
			"sheets": [
				{"properties": {"sheetId": 0, "title": "Summary", "gridProperties": {"rowCount": 100, "columnCount": 26}}},
				{"properties": {"sheetId": 123456, "title": "Raw Data", "gridProperties": {"rowCount": 5000, "columnCount": 8}}}
			]
		}`))
	}))

	got, err := c.GetSpreadsheet(context.Background(), "sheet-0001")
	gt.NoError(t, err).Required()
	gt.String(t, gotPath).Equal("/v4/spreadsheets/sheet-0001")
	gt.String(t, gotFields).Equal("spreadsheetId,spreadsheetUrl,properties.title,sheets.properties(sheetId,title,gridProperties(rowCount,columnCount))")

	gt.Value(t, *got).Equal(googletool.Spreadsheet{
		ID:    "sheet-0001",
		Title: "Budget",
		URL:   "https://docs.google.com/spreadsheets/d/sheet-0001/edit",
		Sheets: []googletool.Sheet{
			{ID: 0, Title: "Summary", Rows: 100, Columns: 26},
			{ID: 123456, Title: "Raw Data", Rows: 5000, Columns: 8},
		},
	})
}

func TestGetValues(t *testing.T) {
	t.Run("escapes the range and renders every cell as text", func(t *testing.T) {
		var gotPath, gotRender, gotDimension string
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotRender = r.URL.Query().Get("valueRenderOption")
			gotDimension = r.URL.Query().Get("majorDimension")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"range": "'Raw Data'!A1:C2",
				"majorDimension": "ROWS",
				"values": [["name", "amount", "paid"], ["Alice", 1200, true]]
			}`))
		}))

		got, err := c.GetValues(context.Background(), "sheet-0001", "'Raw Data'!A1:C2")
		gt.NoError(t, err).Required()
		gt.String(t, gotPath).Equal("/v4/spreadsheets/sheet-0001/values/'Raw Data'!A1:C2")
		gt.String(t, gotRender).Equal("FORMATTED_VALUE")
		gt.String(t, gotDimension).Equal("ROWS")

		gt.String(t, got.Range).Equal("'Raw Data'!A1:C2")
		gt.Value(t, got.Rows).Equal([][]string{
			{"name", "amount", "paid"},
			{"Alice", "1200", "true"},
		})
	})

	t.Run("an empty sheet yields no rows", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"range": "'Empty'!A1:Z1000", "majorDimension": "ROWS"}`))
		}))

		got, err := c.GetValues(context.Background(), "sheet-0001", "'Empty'")
		gt.NoError(t, err).Required()
		gt.String(t, got.Range).Equal("'Empty'!A1:Z1000")
		gt.Array(t, got.Rows).Length(0)
	})
}
