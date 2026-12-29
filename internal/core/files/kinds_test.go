package files

import "testing"

func TestTheContentSaysWhatAFileIs(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n"
	for _, test := range []struct{ name, start, want string }{
		{"a.png", png, "image/png"},
		{"a.PNG", png, "image/png"},
		{"a.jpg", png, unknown}, // The name and the content disagree.
		{"a.png", "<html><script>", unknown},
		{"a.svg", "<svg><script>", unknown},
		{"a.pdf", "%PDF-1.7", "application/pdf"},
		{"a.pdf", "<html>", unknown},
		{"a.mp4", "\x00\x00\x00\x18ftypisom", "video/mp4"},
		{"a.mp4", "<html>", unknown},
		{"a.mp3", "ID3\x03", "audio/mpeg"},
		{"a.docx", "PK\x03\x04", unknown},
		{"a.png", "", unknown},
	} {
		if got := typeOf(test.name, []byte(test.start)); got != test.want {
			t.Errorf("%s with %q is %s, want %s", test.name, test.start, got, test.want)
		}
	}
	for start, want := range map[string]bool{"MZ\x90": true, "\x7fELF": true, "#!/bin/sh": true, "%PDF": false, "": false} {
		if isProgram([]byte(start)) != want {
			t.Errorf("%q: want %v", start, want)
		}
	}
}

func TestANameHasNothingHidden(t *testing.T) {
	for name, want := range map[string]string{
		"  brief.pdf ":           "brief.pdf",
		"photo\u202egpj.exe":     "photogpj.exe",
		"a/b\\c.pdf":             "a-b-c.pdf",
		"line\nbreak\x00.pdf":    "linebreak.pdf",
		"Orçamento – março.xlsx": "Orçamento – março.xlsx",
	} {
		if got := clean(name); got != want {
			t.Errorf("%q becomes %q, want %q", name, got, want)
		}
	}
}
