package googletool_test

import (
	"testing"

	"github.com/m-mizutani/goerr/v2"
	"github.com/m-mizutani/gt"
	googletool "github.com/m-mizutani/hecatoncheires/pkg/agent/tool/google"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/errutil"
)

const testFileID = "1AbCdEfGhIjKlMnOpQrStUvWxYz_0123456789-abcd"

func TestParseFileRef(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		want googletool.FileRefForTest
	}{
		{
			name: "bare file id",
			in:   testFileID,
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "bare file id with surrounding spaces",
			in:   "  " + testFileID + "\n",
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "document edit url",
			in:   "https://docs.google.com/document/d/" + testFileID + "/edit",
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "document url with account segment and tab query",
			in:   "https://docs.google.com/document/u/1/d/" + testFileID + "/edit?tab=t.0#heading=h.abc",
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "presentation url with slide fragment",
			in:   "https://docs.google.com/presentation/d/" + testFileID + "/edit#slide=id.p",
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "spreadsheet url with gid fragment",
			in:   "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit#gid=123456",
			want: googletool.FileRefForTest{ID: testFileID, GID: 123456, HasGID: true},
		},
		{
			name: "spreadsheet url with gid zero",
			in:   "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit#gid=0",
			want: googletool.FileRefForTest{ID: testFileID, GID: 0, HasGID: true},
		},
		{
			name: "spreadsheet url with gid query",
			in:   "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit?gid=42",
			want: googletool.FileRefForTest{ID: testFileID, GID: 42, HasGID: true},
		},
		{
			name: "fragment gid wins over query gid",
			in:   "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit?gid=42#gid=7&range=A1",
			want: googletool.FileRefForTest{ID: testFileID, GID: 7, HasGID: true},
		},
		{
			name: "unparsable gid only loses the tab hint",
			in:   "https://docs.google.com/spreadsheets/d/" + testFileID + "/edit#gid=abc",
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "drive file url",
			in:   "https://drive.google.com/file/d/" + testFileID + "/view?usp=sharing",
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "drive open url",
			in:   "https://drive.google.com/open?id=" + testFileID,
			want: googletool.FileRefForTest{ID: testFileID},
		},
		{
			name: "slack formatted link",
			in:   "<https://docs.google.com/document/d/" + testFileID + "/edit|Design Review>",
			want: googletool.FileRefForTest{ID: testFileID},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := googletool.ParseFileRefForTest(tc.in)
			gt.NoError(t, err).Required()
			gt.Value(t, got).Equal(tc.want)
		})
	}
}

func TestParseFileRefRejects(t *testing.T) {
	testCases := []struct {
		name    string
		in      string
		message string
	}{
		{name: "empty", in: "", message: "file is required"},
		{name: "only spaces", in: "   ", message: "file is required"},
		{name: "a plain word", in: "budget", message: "docs.google.com or drive.google.com"},
		{name: "another host", in: "https://example.com/document/d/" + testFileID + "/edit", message: "docs.google.com or drive.google.com"},
		{name: "look-alike host", in: "https://docs.google.com.example.com/document/d/" + testFileID + "/edit", message: "docs.google.com or drive.google.com"},
		{name: "published to the web link", in: "https://docs.google.com/document/d/e/2PACX-1vTabcdefghij/pub", message: "published-to-the-web"},
		{name: "url without a file id", in: "https://docs.google.com/document/u/0/", message: "could not find a file ID"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := googletool.ParseFileRefForTest(tc.in)
			gt.Value(t, err).NotNil().Required()
			gt.String(t, err.Error()).Contains(tc.message)
			// Every rejection is the model's to fix, never an operator's.
			gt.Bool(t, goerr.HasTag(err, errutil.TagBenign)).True()
		})
	}
}
