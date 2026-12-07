package receipt

import (
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/verify"
)

// The reason a check one size larger isn't claimed can name a file of the
// checked repository, which an agent named. The receipt is posted as a
// comment, so the reason is literal text there: a name can't mention anyone,
// link anywhere or open markup, and a | in it doesn't end the table's cell
// (#960).
func TestALargerReasonIsLiteralInTheReceipt960(t *testing.T) {
	const cant = "the explorer can't be made one size larger: "
	for _, tc := range []struct {
		name, message, want, raw string
	}{
		{"a mention", cant + "@octocat.go doesn't parse", "&#64;octocat&#46;go doesn't parse", "@octocat"},
		{"a link", cant + "www.example.com.go isn't a regular file", "www&#46;example", "www.example"},
		{"markup", cant + "<img src=x>.go doesn't parse", "&lt;img src=x&gt;.go", "<img"},
		{"a cell's end", cant + "a|b.go doesn't parse", "a&#124;b.go", "a|b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := Markdown(&verify.Report{Project: "counter", Bounds: map[string]string{"Limit": "2"},
				Larger: &verify.Larger{Bounds: map[string]string{"Limit": "3"}, Message: tc.message + "\nmore detail"}})
			var row string
			for _, line := range strings.Split(md, "\n") {
				if strings.HasPrefix(line, "| One size larger |") {
					row = line
				}
			}
			if !strings.HasPrefix(row, "| One size larger | ➖ not claimed | <code>") || !strings.HasSuffix(row, "</code> |") {
				t.Fatalf("the row doesn't carry the reason as code: %q", row)
			}
			if !strings.Contains(row, tc.want) || strings.Contains(row, tc.raw) {
				t.Errorf("the row %q should hold %q and never %q", row, tc.want, tc.raw)
			}
			if strings.Count(row, " | ") != 2 || strings.Contains(row, "more detail") {
				t.Errorf("the row isn't one row of three cells: %q", row)
			}
		})
	}
}
