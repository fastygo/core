package panel

import (
	"strings"
	"testing"
)

func TestRenderMarkdownBlocks(t *testing.T) {
	got := renderMarkdown("# Title\n\n1. one\n2. two\n\n> quoted\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n- item")
	for _, want := range []string{"<h1>Title</h1>", "<ol><li>one</li><li>two</li></ol>", "<blockquote><p>quoted</p></blockquote>", "<table><thead><tr><th>A</th><th>B</th></tr></thead><tbody><tr><td>1</td><td>2</td></tr></tbody></table>", "<ul><li>item</li></ul>"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	bad := renderMarkdown("| <script>x</script> | B |\n|---|---|\n| [x](javascript:alert(1)) | 2 |")
	if strings.Contains(bad, "<script") || strings.Contains(bad, "javascript:") {
		t.Errorf("unsafe table content survived: %s", bad)
	}
}
