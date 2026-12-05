package googletool_test

import (
	"context"
	"strings"
	"testing"

	"github.com/gollem-dev/gollem"
	"github.com/m-mizutani/goerr/v2"
	"github.com/m-mizutani/gt"
	googletool "github.com/m-mizutani/hecatoncheires/pkg/agent/tool/google"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/errutil"
)

const (
	mimeDocument     = "application/vnd.google-apps.document"
	mimeSpreadsheet  = "application/vnd.google-apps.spreadsheet"
	mimePresentation = "application/vnd.google-apps.presentation"
)

// fakeClient is a googletool.Client that answers from fixed values and records
// what the tools asked it for.
type fakeClient struct {
	file        *googletool.File
	fileErr     error
	exportBody  []byte
	spreadsheet *googletool.Spreadsheet
	values      *googletool.Values
	maxBytes    int

	gotFileIDs      []string
	gotExportIDs    []string
	gotExportMimes  []string
	gotValuesRanges []string
}

func (f *fakeClient) GetFile(_ context.Context, fileID string) (*googletool.File, error) {
	f.gotFileIDs = append(f.gotFileIDs, fileID)
	if f.fileErr != nil {
		return nil, f.fileErr
	}
	return f.file, nil
}

func (f *fakeClient) Export(_ context.Context, fileID, mimeType string) ([]byte, error) {
	f.gotExportIDs = append(f.gotExportIDs, fileID)
	f.gotExportMimes = append(f.gotExportMimes, mimeType)
	return f.exportBody, nil
}

func (f *fakeClient) GetSpreadsheet(context.Context, string) (*googletool.Spreadsheet, error) {
	return f.spreadsheet, nil
}

func (f *fakeClient) GetValues(_ context.Context, _ string, a1Range string) (*googletool.Values, error) {
	f.gotValuesRanges = append(f.gotValuesRanges, a1Range)
	return f.values, nil
}

func (f *fakeClient) MaxBytes() int { return f.maxBytes }

func findTool(t *testing.T, tools []gollem.Tool, name string) gollem.Tool {
	t.Helper()
	var found gollem.Tool
	for _, tl := range tools {
		if tl.Spec().Name == name {
			found = tl
		}
	}
	gt.Value(t, found).NotNil().Required()
	return found
}

func runTool(t *testing.T, c googletool.Client, name string, args map[string]any) (map[string]any, error) {
	t.Helper()
	tl := findTool(t, googletool.New(googletool.Deps{Client: c}), name)
	return tl.Run(context.Background(), args)
}

func TestNew(t *testing.T) {
	t.Run("returns no tools when the client is nil", func(t *testing.T) {
		gt.Array(t, googletool.New(googletool.Deps{})).Length(0)
	})

	t.Run("registers the document, spreadsheet and presentation tools", func(t *testing.T) {
		tools := googletool.New(googletool.Deps{Client: &fakeClient{}})
		names := make([]string, 0, len(tools))
		for _, tl := range tools {
			names = append(names, tl.Spec().Name)
		}
		gt.Array(t, names).Equal([]string{
			"google__get_document", "google__get_spreadsheet", "google__get_presentation",
		})
	})

	t.Run("every tool definition passes gollem's own validation", func(t *testing.T) {
		for _, tl := range googletool.New(googletool.Deps{Client: &fakeClient{}}) {
			spec := tl.Spec()
			gt.NoError(t, spec.Validate())
		}
	})
}

func TestGetDocumentTool(t *testing.T) {
	docFile := &googletool.File{
		ID:           testFileID,
		Name:         "Design Review",
		MimeType:     mimeDocument,
		ModifiedTime: "2026-11-01T09:30:00Z",
		WebViewLink:  "https://docs.google.com/document/d/" + testFileID + "/edit",
	}

	t.Run("returns the markdown body without embedded images", func(t *testing.T) {
		fake := &fakeClient{
			file:       docFile,
			exportBody: []byte("# Design Review\n\nBody.\n\n[image1]: <data:image/png;base64,AAAA>\n"),
			maxBytes:   1024,
		}
		got, err := runTool(t, fake, "google__get_document", map[string]any{
			"file": "https://docs.google.com/document/d/" + testFileID + "/edit",
		})
		gt.NoError(t, err).Required()

		gt.Array(t, fake.gotFileIDs).Equal([]string{testFileID})
		gt.Array(t, fake.gotExportIDs).Equal([]string{testFileID})
		gt.Array(t, fake.gotExportMimes).Equal([]string{"text/markdown"})

		gt.Value(t, got["id"]).Equal(testFileID)
		gt.Value(t, got["title"]).Equal("Design Review")
		gt.Value(t, got["url"]).Equal("https://docs.google.com/document/d/" + testFileID + "/edit")
		gt.Value(t, got["modified_time"]).Equal("2026-11-01T09:30:00Z")
		gt.Value(t, got["format"]).Equal("markdown")
		gt.Value(t, got["content"]).Equal("# Design Review\n\nBody.\n\n")
		gt.Value(t, got["truncated"]).Equal(false)
	})

	t.Run("cuts the body at the size limit and says so", func(t *testing.T) {
		fake := &fakeClient{file: docFile, exportBody: []byte("0123456789"), maxBytes: 4}
		got, err := runTool(t, fake, "google__get_document", map[string]any{"file": testFileID})
		gt.NoError(t, err).Required()
		gt.Value(t, got["content"]).Equal("0123")
		gt.Value(t, got["truncated"]).Equal(true)
	})

	t.Run("a spreadsheet is refused and the right tool is named", func(t *testing.T) {
		fake := &fakeClient{
			file:     &googletool.File{ID: testFileID, Name: "Budget", MimeType: mimeSpreadsheet},
			maxBytes: 1024,
		}
		_, err := runTool(t, fake, "google__get_document", map[string]any{"file": testFileID})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.String(t, err.Error()).Contains("google__get_spreadsheet")
		// Nothing is exported for a file the tool does not read.
		gt.Array(t, fake.gotExportIDs).Length(0)
	})

	t.Run("an uploaded office file is refused as unsupported", func(t *testing.T) {
		fake := &fakeClient{
			file: &googletool.File{
				ID:       testFileID,
				Name:     "report.docx",
				MimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			},
			maxBytes: 1024,
		}
		_, err := runTool(t, fake, "google__get_document", map[string]any{"file": testFileID})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.String(t, err.Error()).Contains("only native Google Docs, Sheets and Slides files are supported")
	})

	t.Run("a missing file argument is refused before any request", func(t *testing.T) {
		fake := &fakeClient{file: docFile, maxBytes: 1024}
		_, err := runTool(t, fake, "google__get_document", map[string]any{})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.Array(t, fake.gotFileIDs).Length(0)
	})

	t.Run("a benign metadata error stays benign through the tool", func(t *testing.T) {
		fake := &fakeClient{
			fileErr:  goerr.New("google drive files.get returned HTTP 404", goerr.T(errutil.TagBenign)),
			maxBytes: 1024,
		}
		_, err := runTool(t, fake, "google__get_document", map[string]any{"file": testFileID})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
	})
}

func TestGetPresentationTool(t *testing.T) {
	slidesFile := &googletool.File{
		ID:           testFileID,
		Name:         "Quarterly Update",
		MimeType:     mimePresentation,
		ModifiedTime: "2026-10-20T03:00:00Z",
		WebViewLink:  "https://docs.google.com/presentation/d/" + testFileID + "/edit",
	}

	t.Run("returns the slide text as plain text", func(t *testing.T) {
		fake := &fakeClient{
			file:       slidesFile,
			exportBody: []byte("Quarterly Update\n\nRevenue grew 12%\n"),
			maxBytes:   1024,
		}
		got, err := runTool(t, fake, "google__get_presentation", map[string]any{
			"file": "https://docs.google.com/presentation/d/" + testFileID + "/edit#slide=id.p",
		})
		gt.NoError(t, err).Required()

		gt.Array(t, fake.gotExportMimes).Equal([]string{"text/plain"})
		gt.Value(t, got["title"]).Equal("Quarterly Update")
		gt.Value(t, got["format"]).Equal("text")
		gt.Value(t, got["content"]).Equal("Quarterly Update\n\nRevenue grew 12%\n")
		gt.Value(t, got["truncated"]).Equal(false)
	})

	t.Run("a document is refused and the right tool is named", func(t *testing.T) {
		fake := &fakeClient{
			file:     &googletool.File{ID: testFileID, Name: "Design Review", MimeType: mimeDocument},
			maxBytes: 1024,
		}
		_, err := runTool(t, fake, "google__get_presentation", map[string]any{"file": testFileID})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.String(t, err.Error()).Contains("google__get_document")
	})
}

func TestGetSpreadsheetTool(t *testing.T) {
	newFake := func() *fakeClient {
		return &fakeClient{
			file: &googletool.File{
				ID:           testFileID,
				Name:         "Budget",
				MimeType:     mimeSpreadsheet,
				ModifiedTime: "2026-11-10T00:00:00Z",
				WebViewLink:  "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit",
			},
			spreadsheet: &googletool.Spreadsheet{
				ID:    testFileID,
				Title: "Budget",
				Sheets: []googletool.Sheet{
					{ID: 0, Title: "Summary", Rows: 100, Columns: 26},
					{ID: 123456, Title: "Raw Data", Rows: 5000, Columns: 8},
					{ID: 777, Title: "Bob's", Rows: 10, Columns: 2},
				},
			},
			values: &googletool.Values{
				Range: "Summary!A1:B3",
				Rows: [][]string{
					{"name", "note"},
					{"Alice", "paid, in full"},
					{"Bob", ""},
				},
			},
			maxBytes: 1024,
		}
	}

	t.Run("reads the first sheet and lists every sheet", func(t *testing.T) {
		fake := newFake()
		got, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{"file": testFileID})
		gt.NoError(t, err).Required()

		gt.Array(t, fake.gotValuesRanges).Equal([]string{"'Summary'"})

		gt.Value(t, got["title"]).Equal("Budget")
		gt.Value(t, got["sheet"]).Equal("Summary")
		gt.Value(t, got["range"]).Equal("Summary!A1:B3")
		gt.Value(t, got["format"]).Equal("csv")
		gt.Value(t, got["content"]).Equal("name,note\nAlice,\"paid, in full\"\nBob,\n")
		gt.Value(t, got["rows_returned"]).Equal(3)
		gt.Value(t, got["truncated"]).Equal(false)

		sheets := gt.Cast[[]map[string]any](t, got["sheets"])
		gt.Array(t, sheets).Length(3).Required()
		gt.Value(t, sheets[0]).Equal(map[string]any{"title": "Summary", "rows": 100, "columns": 26})
		gt.Value(t, sheets[1]).Equal(map[string]any{"title": "Raw Data", "rows": 5000, "columns": 8})
		gt.Value(t, sheets[2]).Equal(map[string]any{"title": "Bob's", "rows": 10, "columns": 2})
	})

	t.Run("reads the sheet the url's gid points at", func(t *testing.T) {
		fake := newFake()
		got, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{
			"file": "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit#gid=123456",
		})
		gt.NoError(t, err).Required()
		gt.Array(t, fake.gotValuesRanges).Equal([]string{"'Raw Data'"})
		gt.Value(t, got["sheet"]).Equal("Raw Data")
	})

	t.Run("the sheet argument wins over the url's gid", func(t *testing.T) {
		fake := newFake()
		got, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{
			"file":  "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit#gid=123456",
			"sheet": "Summary",
		})
		gt.NoError(t, err).Required()
		gt.Array(t, fake.gotValuesRanges).Equal([]string{"'Summary'"})
		gt.Value(t, got["sheet"]).Equal("Summary")
	})

	t.Run("a gid matching no sheet falls back to the first sheet", func(t *testing.T) {
		fake := newFake()
		got, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{
			"file": "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit#gid=999",
		})
		gt.NoError(t, err).Required()
		gt.Value(t, got["sheet"]).Equal("Summary")
	})

	t.Run("quotes the sheet title and appends the range", func(t *testing.T) {
		fake := newFake()
		_, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{
			"file":  testFileID,
			"sheet": "Bob's",
			"range": " A201:F400 ",
		})
		gt.NoError(t, err).Required()
		gt.Array(t, fake.gotValuesRanges).Equal([]string{"'Bob''s'!A201:F400"})
	})

	t.Run("an unknown sheet title is refused with the available titles", func(t *testing.T) {
		fake := newFake()
		_, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{
			"file":  testFileID,
			"sheet": "Missing",
		})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.String(t, err.Error()).Contains("Summary, Raw Data, Bob's")
		gt.Array(t, fake.gotValuesRanges).Length(0)
	})

	t.Run("a range naming a sheet is refused", func(t *testing.T) {
		fake := newFake()
		_, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{
			"file":  testFileID,
			"range": "Summary!A1:B2",
		})
		gt.Value(t, err).NotNil().Required()
		gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		gt.Array(t, fake.gotValuesRanges).Length(0)
	})

	t.Run("stops on a row boundary at the size limit", func(t *testing.T) {
		fake := newFake()
		// "name,note\n" is 10 bytes and the second row brings it to 32.
		fake.maxBytes = 20
		got, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{"file": testFileID})
		gt.NoError(t, err).Required()
		gt.Value(t, got["content"]).Equal("name,note\n")
		gt.Value(t, got["rows_returned"]).Equal(1)
		gt.Value(t, got["truncated"]).Equal(true)
	})

	t.Run("an empty sheet returns no rows and is not truncated", func(t *testing.T) {
		fake := newFake()
		fake.values = &googletool.Values{Range: "Summary!A1:Z100"}
		got, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{"file": testFileID})
		gt.NoError(t, err).Required()
		gt.Value(t, got["content"]).Equal("")
		gt.Value(t, got["rows_returned"]).Equal(0)
		gt.Value(t, got["truncated"]).Equal(false)
	})

	t.Run("a spreadsheet without sheets is an error", func(t *testing.T) {
		fake := newFake()
		fake.spreadsheet = &googletool.Spreadsheet{ID: testFileID, Title: "Budget"}
		_, err := runTool(t, fake, "google__get_spreadsheet", map[string]any{"file": testFileID})
		gt.Value(t, err).NotNil()
	})
}

func TestToolDescriptionsNameTheSharingRequirement(t *testing.T) {
	// A file the service account cannot see is the commonest failure, and the
	// description is where the model learns to expect it.
	for _, tl := range googletool.New(googletool.Deps{Client: &fakeClient{}}) {
		spec := tl.Spec()
		gt.Bool(t, strings.Contains(spec.Description, "shared with the account")).True()
	}
}
