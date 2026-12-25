package sdk_test

import (
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestRichKeepsOnlyTheFormatsItKnows(t *testing.T) {
	link := ` target="_blank" rel="noopener noreferrer nofollow"`
	for name, test := range map[string]struct{ text, want string }{
		"formats":         {`<h2>A</h2><p><strong>b</strong> <em>c</em><br>d</p><ul><li><p>e</p></li></ul>`, `<h2>A</h2><p><strong>b</strong> <em>c</em><br>d</p><ul><li><p>e</p></li></ul>`},
		"font and color":  {`<p><span data-size="18" data-font="georgia" data-ink="#B91C1C" style="color:red" class="x">a</span></p>`, `<p><span data-size="18" data-font="georgia" data-ink="#b91c1c">a</span></p>`},
		"unknown values":  {`<p><span data-size="999" data-font="x&quot; onclick=" data-ink="red;">a</span></p>`, `<p>a</p>`},
		"script":          {`<p>a<script>alert(1)</script><img src=x onerror=alert(1)></p>`, `<p>a</p>`},
		"only script":     {`<script>alert(1)</script>`, ``},
		"handler":         {`<p onclick="alert(1)" id="x">a</p>`, `<p>a</p>`},
		"dangerous link":  {`<p><a href="java&#10;script:alert(1)">a</a><a href=" JAVASCRIPT:alert(1)">b</a><a href="data:text/html,x">c</a></p>`, `<p>abc</p>`},
		"link":            {`<p><a href="https://example.com/?a=1&b=2" onclick="x">a</a></p>`, `<p><a href="https://example.com/?a=1&amp;b=2"` + link + `>a</a></p>`},
		"e-mail":          {`<p><a href="mailto:a@example.com">a</a></p>`, `<p><a href="mailto:a@example.com"` + link + `>a</a></p>`},
		"broken quotes":   {`<p><a href='https://example.com/"><img src=x onerror=alert(1)>'>a</a></p>`, `<p><a href="https://example.com/%22%3E%3Cimg%20src=x%20onerror=alert%281%29%3E"` + link + `>a</a></p>`},
		"svg":             {`<svg><style><img src=x onerror=alert(1)></style></svg><p>a</p>`, `<p>a</p>`},
		"math confusion":  {`<math><mtext><table><mglyph><style><!--</style><img title="--&gt;&lt;img src=1 onerror=alert(1)&gt;"></table></mtext></math><p>a</p>`, `<p>a</p>`},
		"escaped text":    {`<p>1 &lt; 2 &amp; &lt;script&gt;</p>`, `<p>1 &lt; 2 &amp; &lt;script&gt;</p>`},
		"pasted from web": {`<div><h1>A</h1><b>b</b><table><tr><td>c</td></tr></table></div>`, `<h2>A</h2><strong>b</strong>c`},
		"nothing to read": {`<p> </p><p><br></p>`, ``},
	} {
		if got := sdk.Rich(test.text); got != test.want {
			t.Errorf("%s: got  %s\nwant %s", name, got, test.want)
		}
		if once := sdk.Rich(test.text); sdk.Rich(once) != once {
			t.Errorf("%s: cleaning twice changes the text", name)
		}
	}
}

func TestPlainText(t *testing.T) {
	if got := sdk.PlainText(`<h2>Goals</h2><p>Sell &amp; grow<br>more</p><ul><li><p>one</p></li><li><p>two</p></li></ul>`); got != "Goals\nSell & grow\nmore\none\ntwo" {
		t.Errorf("got %q", got)
	}
}

func TestMentions(t *testing.T) {
	const ana, bia = "0190a1b2-0000-7000-8000-000000000001", "0190a1b2-0000-7000-8000-000000000002"
	names := map[string]string{ana: `Ana <"Lima">`, sdk.EveryoneID: "Everyone"}
	for name, test := range map[string]struct{ text, want string }{
		"name of now":  {`<p>Hi <span data-mention="` + ana + `" class="x" onclick="y">@Old <b>name</b></span>!</p>`, `<p>Hi <span data-mention="` + ana + `">@Ana &lt;&#34;Lima&#34;&gt;</span>!</p>`},
		"only a call":  {`<p><span data-mention="all"></span></p>`, `<p><span data-mention="all">@Everyone</span></p>`},
		"nobody":       {`<p><span data-mention="` + bia + `">@Bia</span></p>`, `<p>@Bia</p>`},
		"not a person": {`<p><span data-mention="x&quot;y">@X</span></p>`, `<p>@X</p>`},
	} {
		if got := sdk.RichTalk(test.text, names); got != test.want {
			t.Errorf("%s: got  %s\nwant %s", name, got, test.want)
		}
	}
	text := `<p><span data-mention="` + bia + `">@Bia</span> <strong><span data-mention="all">@x</span></strong> <span data-mention="` + bia + `"></span></p>`
	if got := sdk.RichMentions(text); len(got) != 2 || got[0] != bia || got[1] != sdk.EveryoneID {
		t.Errorf("got %q", got)
	}
	if got := sdk.Rich(text); got != `<p>@Bia <strong>@x</strong> </p>` {
		t.Errorf("a text that is not a comment kept a mention: %s", got)
	}
}
