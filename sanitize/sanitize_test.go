package sanitize

import "testing"

func TestHTMLRemovesScriptAndHandlers(t *testing.T) {
	cases := map[string]string{
		`<p onclick="x()">Hi <script>alert(1)</script><b>there</b></p>`: "<p>Hi <b>there</b></p>",
		`<a href="javascript:alert(1)">x</a>`:                           "<a>x</a>",
		`<a href="https://example.com" target="_blank">x</a>`:           `<a href="https://example.com" rel="noopener noreferrer">x</a>`,
		`<div><img src=x onerror=alert(1)>text</div>`:                   "text",
		`<iframe src="https://evil"></iframe>ok`:                        "ok",
	}
	for in, want := range cases {
		if got := HTML(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCheckUploadUsesBytes(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	if u, ok := CheckUpload(png); !ok || !u.Image {
		t.Fatalf("png refused: %+v", u)
	}
	if _, ok := CheckUpload([]byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>")); ok {
		t.Fatal("svg accepted")
	}
	if _, ok := CheckUpload([]byte("<html><body>hi</body></html>")); ok {
		t.Fatal("html accepted")
	}
}
