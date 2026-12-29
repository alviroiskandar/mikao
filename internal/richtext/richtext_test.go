package richtext

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

var options = Options{
	Mentions: map[string]User{"https://a.example/@bob": {"1", "bob", ""}, "https://far.example/@eve": {"2", "eve", "far.example"}},
	Tags:     []string{"mikao"},
}

// compact writes a tree so that tests can be read.
func compact(nodes []ContentNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Kind {
		case KindText:
			b.WriteString(n.Text)
		case KindBreak:
			b.WriteString("|")
		default:
			b.WriteString("[" + string(n.Kind))
			for _, field := range []string{n.URL, n.Username, n.Host, n.Text} {
				if field != "" {
					b.WriteString(" " + field)
				}
			}
			if len(n.In) > 0 {
				b.WriteString(": " + compact(n.In))
			}
			b.WriteString("]")
		}
	}
	return b.String()
}

func TestParse(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ source, want string }{
		"nothing":    {"", ""},
		"paragraphs": {"<p>Hello,<br />you</p><p>and <strong>all</strong> <em>others</em></p>", "[paragraph: Hello,|you][paragraph: and [bold: all] [italic: others]]"},
		"spaces":     {"\n<p> a \n\t b<br>\n c </p>\n", "[paragraph: a b|c]"},
		"no paragraph": {
			"plain <u>text</u><p>and more</p>", "[paragraph: plain [underline: text]][paragraph: and more]",
		},
		"a quote":     {"<blockquote><p>one</p><p>two</p></blockquote>", "[quote: [paragraph: one][paragraph: two]]"},
		"a list":      {"<ul> <li>a</li>\n<li>b<ol><li>c</li></ol></li> </ul>", "[list: [item: [paragraph: a]][item: [paragraph: b][orderedList: [item: [paragraph: c]]]]]"},
		"loose items": {"<li>a</li><ul>b<li>c</li></ul>", "[paragraph: a][list: [item: [paragraph: b]][item: [paragraph: c]]]"},
		"code":        {"<pre><code>if x {\n  y &lt; 1\n}\n</code></pre><p><code>a  b</code></p>", "[pre if x {\n  y < 1\n}][paragraph: [code a b]]"},
		"ruby":        {"<p><ruby>漢字<rp>(</rp><rt>かんじ</rt><rp>)</rp></ruby></p>", "[paragraph: [ruby かんじ: 漢字]]"},
		"a mention": {
			`<p><span class="h-card"><a href="https://a.example/@bob" class="u-url mention">@<span>bob</span></a></span> hi</p>`,
			"[paragraph: [mention bob] hi]",
		},
		"a mention that calls itself another": {`<a href="https://far.example/@eve">@bob</a>`, "[paragraph: [mention eve far.example]]"},
		"no mention": {
			`<a href="https://evil.example/" class="u-url mention">@bob</a>`, "[paragraph: [link https://evil.example/ @bob]]",
		},
		"tags": {
			`<a href="https://a.example/tags/mikao" class="mention hashtag" rel="tag">#<span>Mikao</span></a> <a class="hashtag" href="https://evil.example/">#other</a>`,
			"[paragraph: [tag Mikao] [link https://evil.example/ #other]]",
		},
		"a shortened link": {
			`<a href="https://example.com/a/long/path"><span class="invisible">https://</span><span class="ellipsis">example.com/a/lo</span><span class="invisible">ng/path</span></a>`,
			"[paragraph: [link https://example.com/a/long/path]]",
		},
		"a link that ends early":      {`<a href="https://www.example.com/a/long/path">example.com/a/lo…</a>`, "[paragraph: [link https://www.example.com/a/long/path]]"},
		"a link that pretends":        {`<a href="https://evil.example/">https://bank.example/</a>`, "[paragraph: [link https://evil.example/ https://bank.example/]]"},
		"an ending that hides much":   {`<a href="https://bank.example.evil.example/">bank.example…</a>`, "[paragraph: [link https://bank.example.evil.example/ bank.example…]]"},
		"a link without a text":       {`<a href="https://example.com/"><img src="https://x.example/i.png" onerror="alert(1)"></a>`, "[paragraph: [link https://example.com/]]"},
		"other schemes":               {`<a href="javascript:alert(1)">a</a> <a href="data:text/html,x">b</a> <a href="//x.example">c</a> <a href="/x">d</a> <a>e</a>`, "[paragraph: a b c d e]"},
		"a scheme with control chars": {"<a href=\"java\nscript:alert(1)\">a</a><a href=\"\x01https://x.example\">b</a>", "[paragraph: ab]"},
		"a name in an address":        {`<a href="https://bank.example@evil.example/">a</a>`, "[paragraph: a]"},
		"a backslash":                 {`<a href="https://evil.example\@bank.example/">a</a>`, "[paragraph: a]"},
		"attributes":                  {`<p style="position:fixed" class="x" onclick="alert(1)" id="root">a</p>`, "[paragraph: a]"},
		"what runs or loads": {
			`a<script>alert(1)</script><style>*{}</style><iframe src="https://x.example">i</iframe><svg><script>alert(1)</script><text>t</text></svg><math><mi>m</mi></math><template><p>t</p></template><noscript><p>n</p></noscript><img src=x onerror=alert(1)><video src="https://x.example/v">v</video>b`,
			"[paragraph: avb]",
		},
		"forms":              {`<form action="/logout"><input value="x"><button><p>Log out</p></button></form>`, "[paragraph: Log out]"},
		"a comment":          {"a<!-- <p>x</p> --><![CDATA[y]]>b", "[paragraph: ab]"},
		"blocks inside bold": {"<b>a<p>b</p>c</b>", "[paragraph: [bold: a|b|c]]"},
		"headings":           {"<h1>a</h1><table><tr><td>b</td><td>c</td></tr></table>", "[paragraph: a][paragraph: b][paragraph: c]"},
		"links in links":     {`<a href="https://a.example/">a<table><tr><td><a href="https://b.example/">b</a></td></tr></table></a>`, "[paragraph: [link https://a.example/ ab]]"},
		"an escaped tag":     {"<p>&lt;script&gt;alert(1)&lt;/script&gt; &amp;lt;</p>", "[paragraph: <script>alert(1)</script> &lt;]"},
		"unfinished":         {"<p>a <b>b <a href=\"https://x.example", "[paragraph: a [bold: b ]]"},
		"the quote's link":   {`<p class="quote-inline">RE: <a href="https://a.example/1">https://a.example/1</a></p><p>a</p>`, "[paragraph: RE: [link https://a.example/1]][paragraph: a]"},
	} {
		got := compact(Parse(c.source, options))
		if got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
	quoting := options
	quoting.Quotes = true
	if got := compact(Parse(`<p class="quote-inline">RE: x</p><p>a</p>`, quoting)); got != "[paragraph: a]" {
		t.Errorf("a post whose quote shows: got %s", got)
	}
}

// check makes sure that a tree has the form that the package promises.
func check(t *testing.T, name string, nodes []ContentNode) (count, depth int) {
	t.Helper()
	isBlock := map[ContentKind]bool{KindParagraph: true, KindPre: true, KindQuote: true, KindList: true, KindOrderedList: true, KindCut: true}
	hasNodes := map[ContentKind]bool{
		KindParagraph: true, KindQuote: true, KindList: true, KindOrderedList: true, KindItem: true,
		KindBold: true, KindItalic: true, KindUnderline: true, KindStrike: true, KindRuby: true,
	}
	var walk func(nodes []ContentNode, in ContentKind, level int)
	walk = func(nodes []ContentNode, in ContentKind, level int) {
		depth = max(depth, level)
		for _, n := range nodes {
			count++
			switch in {
			case "", KindQuote, KindItem:
				if !isBlock[n.Kind] {
					t.Fatalf("%s: %s in %q", name, n.Kind, in)
				}
			case KindList, KindOrderedList:
				if n.Kind != KindItem {
					t.Fatalf("%s: %s in %q", name, n.Kind, in)
				}
			default:
				if isBlock[n.Kind] || n.Kind == KindItem {
					t.Fatalf("%s: %s in %q", name, n.Kind, in)
				}
			}
			if hasNodes[n.Kind] != (len(n.In) > 0) {
				t.Fatalf("%s: %s has %d nodes", name, n.Kind, len(n.In))
			}
			if u, err := url.Parse(n.URL); n.Kind == KindLink && (err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "") {
				t.Fatalf("%s: a link to %q", name, n.URL)
			}
			walk(n.In, n.Kind, level+1)
		}
	}
	walk(nodes, "", 1)
	return count, depth
}

func TestLimits(t *testing.T) {
	t.Parallel()
	many := func(text string) string { return strings.Repeat(text, 200_000/len(text)) }
	for name, source := range map[string]string{
		"text": many("word "), "one word": many("x"), "bold": many("<b>"), "bold with text": many("<b>x"), "quotes": many("<blockquote>x"),
		"lists": many("<ul><li>x"), "tables": many("<table><tr><td>x"), "tables alone": many("<table>"), "links": many(`<a href="https://x.example">x</a>`),
		"breaks": many("<br>"), "paragraphs": many("<p>x</p>"), "mixed up": many("<b><p><i></b>x</p></i>"), "ruby": many("<ruby>x<rt>y"),
		"divs": many("<div>"), "buttons": many("<p><button>"), "fonts": many("<font><p>"), "entities": many("&lt;"), "attributes": "<p " + many("a=b ") + ">x",
		"items": many("<li>x"), "broken text": many("\xff\xfe"), "nested spans": many("<span>x"), "svg": many("<svg><p>"), "selects": many("<select><option>"),
	} {
		began := time.Now()
		nodes := Parse(source, options)
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%s took %s", name, took)
		}
		count, depth := check(t, name, nodes)
		// A paragraph and the mark at the end do not count.
		if count > 2*maxNodes+1 || depth > 2*maxDepth {
			t.Errorf("%s: %d nodes, %d deep", name, count, depth)
		}
		if len(nodes) == 0 || nodes[len(nodes)-1].Kind != KindCut {
			t.Errorf("%s: does not say that it is cut", name)
		}
		if _, err := json.Marshal(nodes); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		Plain(nodes)
	}
}

func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"<p>a<b>b</p>c</b>", `<ul><a href="https://x.example"><li><p>`, "<ruby><rt><p>x</ruby><li>", "<pre><p>\n<blockquote>x<br>", "<b><ul><li>a</b>b<table>c",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) { check(t, source, Parse(source, options)) })
}

func TestPlain(t *testing.T) {
	t.Parallel()
	source := `<p>Hi <a href="https://far.example/@eve">@bob</a>,<br><b>see</b> <a href="https://evil.example/">https://bank.example/</a></p>` +
		`<blockquote><p>a<br>b</p></blockquote><ul><li>one</li><li>two</li></ul><pre>x
  y</pre><p><ruby>a<rt>b</rt></ruby> #<a href="https://a.example/">c</a></p>`
	want := "Hi @eve@far.example,\nsee https://bank.example/ (https://evil.example/)\n\n> a\n> b\n\n- one\n- two\n\nx\n  y\n\na(b) #c (https://a.example/)"
	if got := Plain(Parse(source, options)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
