// Package googletool contains gollem tools that let the AI agent read Google
// Docs, Sheets and Slides files. Every tool is read-only: the client sends only
// GET requests under the drive.readonly scope, and a file is readable only when
// it has been shared with the account the client authenticates as.
package googletool

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/gollem-dev/gollem"
	"github.com/m-mizutani/goerr/v2"
	"github.com/m-mizutani/hecatoncheires/pkg/agent/tool"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/errutil"
)

// Tool names. They are referenced from each other's error messages, which is
// how an agent that picked the wrong tool for a file is told the right one.
const (
	getDocumentToolName     = "google__get_document"
	getSpreadsheetToolName  = "google__get_spreadsheet"
	getPresentationToolName = "google__get_presentation"
)

// Deps groups the dependencies needed to register the Google read tools.
type Deps struct {
	// Client is the Google API client. nil disables every Google tool.
	Client Client
}

// New returns the Google read tools when a client is provided. Returns nil when
// deps.Client is nil — the caller can simply append the result to the agent's
// tool list.
func New(deps Deps) []gollem.Tool {
	if deps.Client == nil {
		return nil
	}
	return []gollem.Tool{
		&getDocumentTool{client: deps.Client},
		&getSpreadsheetTool{client: deps.Client},
		&getPresentationTool{client: deps.Client},
	}
}

const fileParamDescription = "The file's URL (as copied from the browser address bar or a share link) or its bare file ID."

// toolFor names the tool that reads a file of the given Drive MIME type, or ""
// when no tool does.
func toolFor(mimeType string) string {
	switch mimeType {
	case mimeDocument:
		return getDocumentToolName
	case mimeSpreadsheet:
		return getSpreadsheetToolName
	case mimePresentation:
		return getPresentationToolName
	default:
		return ""
	}
}

// resolveFile parses the file argument, loads the file's metadata and checks
// that it is the kind of file the calling tool reads.
//
// The metadata read comes first on purpose: Drive answers 404 for a file the
// account cannot see, which newAPIError tags benign, whereas the Sheets API
// answers the same situation with 403 — indistinguishable from a disabled API,
// which an operator does need to hear about.
func resolveFile(ctx context.Context, c Client, args map[string]any, wantMime string) (*File, *fileRef, error) {
	raw, _ := args["file"].(string)
	ref, err := parseFileRef(raw)
	if err != nil {
		return nil, nil, err
	}

	file, err := c.GetFile(ctx, ref.ID)
	if err != nil {
		return nil, nil, goerr.Wrap(err, "failed to get google file", goerr.V("file_id", ref.ID))
	}
	if file.MimeType != wantMime {
		msg := "this tool cannot read the file: it is a " + file.MimeType + " file"
		if other := toolFor(file.MimeType); other != "" {
			msg += "; call " + other + " instead"
		} else {
			msg += ", and only native Google Docs, Sheets and Slides files are supported (an uploaded Office or PDF file is not)"
		}
		// Benign: the model chose the tool, and the message tells it the fix.
		return nil, nil, goerr.New(msg,
			goerr.V("file_id", ref.ID), goerr.V("mime_type", file.MimeType),
			goerr.T(errutil.TagBenign))
	}
	return file, ref, nil
}

func fileResult(file *File) map[string]any {
	return map[string]any{
		"id":            file.ID,
		"title":         file.Name,
		"url":           file.WebViewLink,
		"modified_time": file.ModifiedTime,
	}
}

// getDocumentTool reads a Google Docs document as Markdown.
type getDocumentTool struct {
	client Client
}

func (t *getDocumentTool) Spec() gollem.ToolSpec {
	return gollem.ToolSpec{
		Name: getDocumentToolName,
		Description: "Read a Google Docs document and return its body as Markdown, with its title and last modified time. " +
			"Only documents shared with the account these tools run as are readable. Embedded images are omitted. " +
			"When truncated is true the body was cut at the size limit and the rest of the document was not read.",
		Parameters: map[string]*gollem.Parameter{
			"file": {
				Type:        gollem.TypeString,
				Description: fileParamDescription,
				Required:    true,
			},
		},
	}
}

func (t *getDocumentTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	file, _, err := resolveFile(ctx, t.client, args, mimeDocument)
	if err != nil {
		return nil, err
	}

	tool.Update(ctx, fmt.Sprintf("Reading Google Doc: %q", file.Name))

	body, err := t.client.Export(ctx, file.ID, exportMarkdown)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to export google document", goerr.V("file_id", file.ID))
	}

	content, truncated := truncateBytes(stripEmbeddedImages(body), t.client.MaxBytes())
	out := fileResult(file)
	out["format"] = "markdown"
	out["content"] = content
	out["truncated"] = truncated
	return out, nil
}

// getPresentationTool reads the text of a Google Slides presentation.
type getPresentationTool struct {
	client Client
}

func (t *getPresentationTool) Spec() gollem.ToolSpec {
	return gollem.ToolSpec{
		Name: getPresentationToolName,
		Description: "Read a Google Slides presentation and return the text on its slides as plain text, in slide order, with its title and last modified time. " +
			"Only presentations shared with the account these tools run as are readable. Images, charts and speaker notes are not included. " +
			"When truncated is true the text was cut at the size limit and the remaining slides were not read.",
		Parameters: map[string]*gollem.Parameter{
			"file": {
				Type:        gollem.TypeString,
				Description: fileParamDescription,
				Required:    true,
			},
		},
	}
}

func (t *getPresentationTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	file, _, err := resolveFile(ctx, t.client, args, mimePresentation)
	if err != nil {
		return nil, err
	}

	tool.Update(ctx, fmt.Sprintf("Reading Google Slides: %q", file.Name))

	body, err := t.client.Export(ctx, file.ID, exportPlainText)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to export google presentation", goerr.V("file_id", file.ID))
	}

	content, truncated := truncateBytes(body, t.client.MaxBytes())
	out := fileResult(file)
	out["format"] = "text"
	out["content"] = content
	out["truncated"] = truncated
	return out, nil
}

// getSpreadsheetTool reads one sheet (tab) of a Google Sheets spreadsheet.
type getSpreadsheetTool struct {
	client Client
}

func (t *getSpreadsheetTool) Spec() gollem.ToolSpec {
	return gollem.ToolSpec{
		Name: getSpreadsheetToolName,
		Description: "Read a Google Sheets spreadsheet. Returns the list of its sheets (tabs) with their sizes, and the cell values of ONE sheet as CSV, showing values as they are displayed (formulas are evaluated). " +
			"Without `sheet`, the sheet the URL points at (its gid) is read, or the first sheet when the URL names none. " +
			"To read another tab, call again with `sheet` set to a title from `sheets`. " +
			"Only spreadsheets shared with the account these tools run as are readable. " +
			"When truncated is true only the first rows_returned rows fit in the size limit; pass `range` to read the rows after them.",
		Parameters: map[string]*gollem.Parameter{
			"file": {
				Type:        gollem.TypeString,
				Description: fileParamDescription,
				Required:    true,
			},
			"sheet": {
				Type:        gollem.TypeString,
				Description: "Title of the sheet (tab) to read, exactly as listed in `sheets`.",
				Required:    false,
			},
			"range": {
				Type:        gollem.TypeString,
				Description: "Cell range within the sheet in A1 notation WITHOUT the sheet name, e.g. \"A1:F200\" or \"A201:F400\". Omit to read the whole sheet.",
				Required:    false,
			},
		},
	}
}

func (t *getSpreadsheetTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	file, ref, err := resolveFile(ctx, t.client, args, mimeSpreadsheet)
	if err != nil {
		return nil, err
	}
	sheetArg, _ := args["sheet"].(string)
	rangeArg, _ := args["range"].(string)
	rangeArg = strings.TrimSpace(rangeArg)
	if strings.Contains(rangeArg, "!") {
		return nil, goerr.New("range must not include a sheet name; pass the sheet title in `sheet`",
			goerr.V("range", rangeArg), goerr.T(errutil.TagBenign))
	}

	tool.Update(ctx, fmt.Sprintf("Reading Google Sheet: %q", file.Name))

	ss, err := t.client.GetSpreadsheet(ctx, file.ID)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to get google spreadsheet", goerr.V("file_id", file.ID))
	}

	sheets := make([]map[string]any, 0, len(ss.Sheets))
	for _, s := range ss.Sheets {
		sheets = append(sheets, map[string]any{
			"title":   s.Title,
			"rows":    s.Rows,
			"columns": s.Columns,
		})
	}

	target, err := selectSheet(ss, sheetArg, ref)
	if err != nil {
		return nil, err
	}

	a1 := quoteSheetTitle(target.Title)
	if rangeArg != "" {
		a1 += "!" + rangeArg
	}
	values, err := t.client.GetValues(ctx, file.ID, a1)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to get google sheet values",
			goerr.V("file_id", file.ID), goerr.V("range", a1))
	}

	content, returned, err := renderCSV(values.Rows, t.client.MaxBytes())
	if err != nil {
		return nil, goerr.Wrap(err, "failed to render sheet values as csv", goerr.V("file_id", file.ID))
	}

	out := fileResult(file)
	out["sheets"] = sheets
	out["sheet"] = target.Title
	out["range"] = values.Range
	out["format"] = "csv"
	out["content"] = content
	out["rows_returned"] = returned
	out["truncated"] = returned < len(values.Rows)
	return out, nil
}

// selectSheet picks the sheet to read: the one named by the sheet argument,
// else the one the URL's gid points at, else the first.
func selectSheet(ss *Spreadsheet, title string, ref *fileRef) (*Sheet, error) {
	if len(ss.Sheets) == 0 {
		return nil, goerr.New("spreadsheet has no sheets", goerr.V("file_id", ss.ID))
	}
	if title != "" {
		for i := range ss.Sheets {
			if ss.Sheets[i].Title == title {
				return &ss.Sheets[i], nil
			}
		}
		titles := make([]string, 0, len(ss.Sheets))
		for _, s := range ss.Sheets {
			titles = append(titles, s.Title)
		}
		// Benign: the model supplied the title, and the list tells it the fix.
		return nil, goerr.New("no sheet with that title; available sheets: "+strings.Join(titles, ", "),
			goerr.V("sheet", title), goerr.T(errutil.TagBenign))
	}
	if ref.HasGID {
		for i := range ss.Sheets {
			if ss.Sheets[i].ID == ref.GID {
				return &ss.Sheets[i], nil
			}
		}
		// A gid that matches nothing (a deleted tab, a stale link) falls through
		// to the first sheet: the result names the sheet that was read, so the
		// substitution is visible rather than silent.
	}
	return &ss.Sheets[0], nil
}

// quoteSheetTitle quotes a sheet title for use in A1 notation. Quoting is
// always valid, and required as soon as the title holds a space or punctuation.
func quoteSheetTitle(title string) string {
	return "'" + strings.ReplaceAll(title, "'", "''") + "'"
}

// renderCSV renders rows as CSV, stopping before the row that would take the
// output past maxBytes. It returns the text and how many rows it holds. Cutting
// on a row boundary keeps every returned row whole — half a row reads as a
// complete one with different values.
func renderCSV(rows [][]string, maxBytes int) (string, int, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	returned := 0
	for _, row := range rows {
		before := buf.Len()
		if err := w.Write(row); err != nil {
			return "", 0, goerr.Wrap(err, "failed to write csv row")
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return "", 0, goerr.Wrap(err, "failed to flush csv row")
		}
		if buf.Len() > maxBytes {
			buf.Truncate(before)
			break
		}
		returned++
	}
	return buf.String(), returned, nil
}
