package googletool

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/m-mizutani/goerr/v2"
	"github.com/m-mizutani/hecatoncheires/pkg/utils/errutil"
)

// fileRef is a parsed `file` argument: the Drive file id, plus the sheet id
// (gid) when the argument was a Sheets URL pointing at one tab.
type fileRef struct {
	ID     string
	GID    int64
	HasGID bool
}

// fileIDPattern matches a bare Drive file id. Drive ids are URL-safe base64
// text; the lower bound only exists to reject an obviously unrelated word.
var fileIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{10,}$`)

// parseFileRef accepts either a bare file id or a Google Docs / Sheets / Slides
// / Drive URL and extracts the file id from it. Every rejection is benign: the
// value comes from the model, and the message tells it what is accepted.
func parseFileRef(raw string) (*fileRef, error) {
	s := strings.TrimSpace(raw)
	// Slack renders a link as <url|label>; a model copying one out of a message
	// may pass it through verbatim.
	s = strings.TrimPrefix(s, "<")
	s = strings.TrimSuffix(s, ">")
	s, _, _ = strings.Cut(s, "|")
	if s == "" {
		return nil, goerr.New("file is required: pass a Google Docs / Sheets / Slides URL or a file ID",
			goerr.T(errutil.TagBenign))
	}

	if fileIDPattern.MatchString(s) {
		return &fileRef{ID: s}, nil
	}

	u, err := url.Parse(s)
	if err != nil {
		return nil, goerr.Wrap(err, "file is neither a file ID nor a parsable URL",
			goerr.V("file", raw), goerr.T(errutil.TagBenign))
	}
	switch strings.ToLower(u.Hostname()) {
	case "docs.google.com", "drive.google.com":
	default:
		return nil, goerr.New("file must be a docs.google.com or drive.google.com URL, or a file ID",
			goerr.V("file", raw), goerr.T(errutil.TagBenign))
	}

	id := u.Query().Get("id")
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i, seg := range segments {
		if seg == "d" && i+1 < len(segments) {
			id = segments[i+1]
			break
		}
	}
	// /d/e/<token> is a "published to the web" link. Its token is not a file id
	// and the Drive API cannot resolve it.
	if id == "e" {
		return nil, goerr.New("published-to-the-web links are not supported; pass the file's normal edit or share URL",
			goerr.V("file", raw), goerr.T(errutil.TagBenign))
	}
	if !fileIDPattern.MatchString(id) {
		return nil, goerr.New("could not find a file ID in the URL",
			goerr.V("file", raw), goerr.T(errutil.TagBenign))
	}

	ref := &fileRef{ID: id}
	// Sheets carries the tab as gid, in the fragment (#gid=123) on an edit URL
	// and in the query (?gid=123) on newer links; the fragment is the tab the
	// browser was showing, so it wins.
	for _, candidate := range []string{gidFrom(u.Fragment), u.Query().Get("gid")} {
		if candidate == "" {
			continue
		}
		gid, err := strconv.ParseInt(candidate, 10, 64)
		if err != nil {
			// Not an error: an unparsable gid only loses the tab hint, and the
			// result names the sheet that was read.
			continue
		}
		ref.GID = gid
		ref.HasGID = true
		break
	}
	return ref, nil
}

// gidFrom reads gid out of a URL fragment such as "gid=123" or
// "gid=123&range=A1".
func gidFrom(fragment string) string {
	values, err := url.ParseQuery(fragment)
	if err != nil {
		return ""
	}
	return values.Get("gid")
}
