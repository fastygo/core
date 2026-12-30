package sanitize

import "testing"

func TestMarkdownSourceKeepsSafeEditorYFigures(t *testing.T) {
	in := "Intro\n\n<figure data-layout=\"box\" data-caption=\"Cap\"><img src=\"/admin/api/uploads/abc\" alt=\"dot.png\" onerror=\"alert(1)\"><figcaption>Cap<cite>Me</cite></figcaption></figure>\n"
	got := MarkdownSource(in)
	want := "Intro\n\n<figure data-layout=\"box\" data-caption=\"Cap\"><img src=\"/admin/api/uploads/abc\" alt=\"dot.png\"><figcaption>Cap<cite>Me</cite></figcaption></figure>\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if again := MarkdownSource(got); again != got {
		t.Fatalf("not idempotent: %q", again)
	}
}

func TestMarkdownSourceDropsUnsafeFiguresAndOtherHTML(t *testing.T) {
	cases := map[string]string{
		`<figure><img src="javascript:alert(1)" alt="x"></figure>`: "<figure></figure>",
		`<p onclick="x()">hi</p>`:                                  "hi",
		`<script>alert(1)</script>ok`:                              "ok",
		`<img src="https://example.com/a.png" alt="a">`:            `<img src="https://example.com/a.png" alt="a">`,
	}
	for in, want := range cases {
		if got := MarkdownSource(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
