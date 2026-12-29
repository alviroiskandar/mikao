// Package richtext reads the HTML that strangers write into a small tree of
// known elements. Whoever shows a text makes elements of its own for the
// nodes, so no markup from outside gets into a page: no attribute, no style
// and no class, and only links to http and https.
//
// The tree is bounded in size and depth, and nests in a way that HTML
// allows. Blocks are only at the top, in quotes and in items; everything
// else holds inline nodes or only text.
package richtext

import (
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ContentKind says what a ContentNode is.
type ContentKind string

// The blocks, with the fields that they have.
const (
	KindParagraph   ContentKind = "paragraph"   // In: inline nodes
	KindPre         ContentKind = "pre"         // Text, with its line breaks
	KindQuote       ContentKind = "quote"       // In: blocks
	KindList        ContentKind = "list"        // In: items
	KindOrderedList ContentKind = "orderedList" // In: items
	KindItem        ContentKind = "item"        // In: blocks
	// KindCut is the last one if the text goes on, but is too long.
	KindCut ContentKind = "cut"
)

// The inline nodes.
const (
	KindText      ContentKind = "text"      // Text
	KindBreak     ContentKind = "break"     // a new line
	KindBold      ContentKind = "bold"      // In: inline nodes
	KindItalic    ContentKind = "italic"    // In: inline nodes
	KindUnderline ContentKind = "underline" // In: inline nodes
	KindStrike    ContentKind = "strike"    // In: inline nodes
	KindRuby      ContentKind = "ruby"      // In: inline nodes, and Text, which goes above them
	KindCode      ContentKind = "code"      // Text
	KindLink      ContentKind = "link"      // URL, and Text if that is another one
	KindMention   ContentKind = "mention"   // ID, Username and Host
	KindTag       ContentKind = "tag"       // Text, without "#"
)

// Values returns all kinds as text, for the TypeScript of the pages.
func (ContentKind) Values() []string {
	return []string{
		string(KindParagraph), string(KindPre), string(KindQuote), string(KindList), string(KindOrderedList), string(KindItem),
		string(KindCut), string(KindText), string(KindBreak), string(KindBold), string(KindItalic), string(KindUnderline),
		string(KindStrike), string(KindRuby), string(KindCode), string(KindLink), string(KindMention), string(KindTag),
	}
}

// ContentNode is a part of a text. Its kind says which fields it has.
type ContentNode struct {
	Kind ContentKind `json:"kind"`
	Text string      `json:"text,omitempty"`
	// URL has the scheme http or https and a host, but may be anywhere.
	URL string `json:"url,omitempty"`
	// ID, Username and Host name a user, like the author of a note.
	ID       string        `json:"id,omitempty"`
	Username string        `json:"username,omitempty"`
	Host     string        `json:"host,omitempty"`
	In       []ContentNode `json:"in,omitempty"`
}

// User is somebody whom a text mentions.
type User struct{ ID, Username, Host string }

// Options says what the server tells of a text besides its HTML. Links are
// mentions and hashtags by this alone, as anybody can write a class.
type Options struct {
	Mentions map[string]User // by the URL of the link
	Tags     []string        // without "#"
	// Quotes leaves out the link to a quoted post, which is for programs
	// that do not show quotes.
	Quotes bool
}

const (
	// maxSource is how many bytes of HTML are read.
	maxSource = 50_000
	// maxNodes is how many nodes a tree has, and maxDepth how deep they
	// nest. What is nested deeper stays, without its element.
	maxNodes = 1500
	maxDepth = 16
	// maxURL is as in web/src/notes/url.ts.
	maxURL = 2048
)

// Parse reads HTML. Of elements that it does not know, only the text
// stays, and of some, such as scripts, nothing. The result is never nil.
func Parse(source string, o Options) []ContentNode {
	r := &reader{options: o, left: maxNodes, start: true, space: true}
	if len(source) > maxSource {
		source, r.cut = strings.ToValidUTF8(source[:maxSource], ""), true
	}
	body := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	parsed, err := html.ParseFragmentWithOptions(strings.NewReader(source), body, html.ParseOptionEnableScripting(false))
	if err != nil {
		// It nests too deep for the parser.
		parsed = []*html.Node{{Type: html.TextNode, Data: textOnly(source)}}
	}
	var out blocks
	for _, n := range parsed {
		r.block(n, &out, 0)
	}
	out.endParagraph(r)
	if r.cut {
		out.done = append(out.done, ContentNode{Kind: KindCut})
	}
	if out.done == nil {
		return []ContentNode{}
	}
	return out.done
}

type reader struct {
	options Options
	// left is how many further nodes the tree may have, and cut whether
	// something is missing at the end.
	left int
	cut  bool
	// start is true at the start of a line, and space where another space
	// would not show. pending is a new line that comes before what follows.
	start, space, pending bool
}

// blocks has those that are complete, and what the next paragraph has so
// far.
type blocks struct {
	done   []ContentNode
	inline []ContentNode
}

func (b *blocks) endParagraph(r *reader) {
	in := b.inline
	for len(in) > 0 {
		last := &in[len(in)-1]
		if last.Kind == KindText {
			last.Text = strings.TrimRight(last.Text, " ")
		}
		if last.Kind != KindBreak && (last.Kind != KindText || last.Text != "") {
			break
		}
		in = in[:len(in)-1]
	}
	if len(in) > 0 {
		b.done = append(b.done, ContentNode{Kind: KindParagraph, In: in})
	}
	b.inline = nil
	r.start, r.space, r.pending = true, true, false
}

// take counts a node, and reports whether there is room for it.
func (r *reader) take() bool {
	if r.left == 0 {
		r.cut = true
		return false
	}
	r.left--
	return true
}

// without are the elements of which not even the text is for readers.
var without = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Template: true, atom.Iframe: true, atom.Noscript: true, atom.Noembed: true,
	atom.Noframes: true, atom.Object: true, atom.Textarea: true, atom.Select: true, atom.Title: true, atom.Head: true, atom.Rp: true,
}

// divides are the elements that begin and end a line.
var divides = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Li: true, atom.Blockquote: true, atom.Ul: true, atom.Ol: true, atom.Pre: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Hr: true,
	atom.Table: true, atom.Tr: true, atom.Td: true, atom.Th: true, atom.Caption: true, atom.Dl: true, atom.Dt: true, atom.Dd: true,
	atom.Article: true, atom.Section: true, atom.Header: true, atom.Footer: true, atom.Figure: true, atom.Figcaption: true,
	atom.Details: true, atom.Summary: true, atom.Address: true, atom.Aside: true, atom.Main: true, atom.Nav: true,
}

var styles = map[atom.Atom]ContentKind{
	atom.B: KindBold, atom.Strong: KindBold, atom.I: KindItalic, atom.Em: KindItalic, atom.U: KindUnderline, atom.Ins: KindUnderline,
	atom.S: KindStrike, atom.Del: KindStrike, atom.Strike: KindStrike, atom.Ruby: KindRuby,
}

func (r *reader) skips(n *html.Node) bool {
	return n.Type != html.ElementNode || n.Namespace != "" || without[n.DataAtom] ||
		r.options.Quotes && n.DataAtom == atom.P && slices.Contains(strings.Fields(attribute(n, "class")), "quote-inline")
}

// block reads a node where blocks can be.
func (r *reader) block(n *html.Node, out *blocks, depth int) {
	if n.Type == html.TextNode {
		r.inline(n, &out.inline, depth)
		return
	}
	if r.skips(n) {
		return
	}
	add := func(kind ContentKind, in []ContentNode) {
		if len(in) > 0 {
			out.done = append(out.done, ContentNode{Kind: kind, In: in})
		}
	}
	_, styled := styles[n.DataAtom]
	switch {
	case styled || n.DataAtom == atom.A || n.DataAtom == atom.Br || n.DataAtom == atom.Code:
		r.inline(n, &out.inline, depth)
	case n.DataAtom == atom.Pre:
		out.endParagraph(r)
		if text := strings.Trim(textOf(n), "\n"); strings.TrimSpace(text) != "" && r.take() {
			out.done = append(out.done, ContentNode{Kind: KindPre, Text: text})
		}
	case n.DataAtom == atom.Blockquote && depth < maxDepth && r.take():
		out.endParagraph(r)
		add(KindQuote, r.within(n, depth+1))
	case n.DataAtom == atom.Ul && depth < maxDepth && r.take():
		out.endParagraph(r)
		add(KindList, r.items(n, depth+1))
	case n.DataAtom == atom.Ol && depth < maxDepth && r.take():
		out.endParagraph(r)
		add(KindOrderedList, r.items(n, depth+1))
	default:
		if divides[n.DataAtom] {
			out.endParagraph(r)
			defer out.endParagraph(r)
		}
		for child := range n.ChildNodes() {
			r.block(child, out, depth)
		}
	}
}

// within reads the blocks in an element.
func (r *reader) within(n *html.Node, depth int) []ContentNode {
	var in blocks
	for child := range n.ChildNodes() {
		r.block(child, &in, depth)
	}
	in.endParagraph(r)
	return in.done
}

// items reads a list. What stands in it outside of items gets one, too.
func (r *reader) items(n *html.Node, depth int) (items []ContentNode) {
	var loose blocks
	add := func(in []ContentNode) {
		if len(in) > 0 {
			items = append(items, ContentNode{Kind: KindItem, In: in})
		}
	}
	endLoose := func() {
		loose.endParagraph(r)
		add(loose.done)
		loose.done = nil
	}
	for child := range n.ChildNodes() {
		if child.DataAtom == atom.Li && r.take() {
			endLoose()
			add(r.within(child, depth))
			continue
		}
		r.block(child, &loose, depth)
	}
	endLoose()
	return items
}

// add adds an inline node, after a new line that is still to come.
func (r *reader) add(into *[]ContentNode, n ContentNode) {
	if r.pending {
		r.pending, r.start, r.space = false, true, true
		if r.take() {
			*into = append(*into, ContentNode{Kind: KindBreak})
		}
	}
	if last := len(*into) - 1; n.Kind == KindText && last >= 0 && (*into)[last].Kind == KindText {
		(*into)[last].Text += n.Text
	} else if !r.take() {
		return
	} else {
		*into = append(*into, n)
	}
	r.start = n.Kind == KindBreak
	r.space = r.start || strings.HasSuffix(n.Text, " ") && n.Kind == KindText
}

// inline reads a node where only inline nodes can be. Blocks become lines.
func (r *reader) inline(n *html.Node, into *[]ContentNode, depth int) {
	if n.Type == html.TextNode {
		text := collapse(n.Data)
		if r.space || r.pending {
			text = strings.TrimPrefix(text, " ")
		}
		if text != "" && (r.left > 0 || !r.cut) {
			r.add(into, ContentNode{Kind: KindText, Text: text})
		}
		return
	}
	if r.skips(n) {
		return
	}
	switch n.DataAtom {
	case atom.Br:
		r.add(into, ContentNode{Kind: KindBreak})
		return
	case atom.Code:
		if text := strings.TrimSpace(collapse(textOf(n))); text != "" {
			r.add(into, ContentNode{Kind: KindCode, Text: text})
		}
		return
	case atom.A:
		if link, ok := r.link(n); ok {
			r.add(into, link)
			return
		}
	}
	if kind := styles[n.DataAtom]; kind != "" && depth < maxDepth && r.take() {
		styled := ContentNode{Kind: kind}
		for child := range n.ChildNodes() {
			if kind == KindRuby && (child.DataAtom == atom.Rt || child.DataAtom == atom.Rtc) {
				styled.Text = strings.TrimSpace(styled.Text + " " + strings.TrimSpace(collapse(textOf(child))))
				continue
			}
			r.inline(child, &styled.In, depth+1)
		}
		if len(styled.In) > 0 {
			*into = append(*into, styled)
		}
		return
	}
	if divides[n.DataAtom] {
		r.pending = r.pending || !r.start
	}
	for child := range n.ChildNodes() {
		r.inline(child, into, depth)
	}
	if divides[n.DataAtom] {
		r.pending = r.pending || !r.start
	}
}

// link reads a link. It returns false if there is nowhere to go.
func (r *reader) link(n *html.Node) (ContentNode, bool) {
	href := attribute(n, "href")
	if user, ok := r.options.Mentions[href]; ok && href != "" {
		// Never what the link says, which could be somebody else's name.
		return ContentNode{Kind: KindMention, ID: user.ID, Username: user.Username, Host: user.Host}, true
	}
	label := strings.TrimSpace(collapse(textOf(n)))
	if name, ok := strings.CutPrefix(label, "#"); ok {
		if slices.ContainsFunc(r.options.Tags, func(tag string) bool { return strings.EqualFold(tag, name) }) {
			return ContentNode{Kind: KindTag, Text: name}, true
		}
	}
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || len(u.String()) > maxURL {
		return ContentNode{}, false
	}
	link := ContentNode{Kind: KindLink, URL: u.String()}
	if !isAddress(label, link.URL) {
		link.Text = label
	}
	return link, true
}

// isAddress reports whether a label is nothing but the address, which can
// lack its beginning and its end: programs shorten long ones.
func isAddress(label, address string) bool {
	withoutScheme := func(text string) string {
		return strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(text, "https://"), "http://"), "www.")
	}
	label, address = withoutScheme(label), withoutScheme(address)
	if start, ok := strings.CutSuffix(strings.TrimSuffix(label, "..."), "\u2026"); ok || strings.HasSuffix(label, "...") {
		// It must reach beyond the host.
		return strings.Contains(start, "/") && strings.HasPrefix(address, start)
	}
	return strings.TrimSuffix(label, "/") == strings.TrimSuffix(address, "/")
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

// textOf returns the text in an element, with the line breaks it has.
func textOf(n *html.Node) string {
	var b strings.Builder
	var read func(*html.Node)
	read = func(n *html.Node) {
		for child := range n.ChildNodes() {
			switch {
			case child.Type == html.TextNode:
				b.WriteString(child.Data)
			case child.Type != html.ElementNode || child.Namespace != "" || without[child.DataAtom]:
			case child.DataAtom == atom.Br:
				b.WriteString("\n")
			default:
				read(child)
			}
		}
	}
	read(n)
	return b.String()
}

// textOnly returns the text of HTML without knowing what belongs to what.
func textOnly(source string) string {
	var b strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(source))
	skipping := false
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			if !skipping {
				b.Write(tokens.Text())
			}
		case html.StartTagToken:
			name, _ := tokens.TagName()
			tag := atom.Lookup(name)
			// The tokenizer takes all up to their end for one text.
			skipping = without[tag]
			if divides[tag] || tag == atom.Br {
				b.WriteString(" ")
			}
		default:
			skipping = false
		}
	}
}

// collapse makes one space of all that HTML takes for one.
func collapse(text string) string {
	const spaces = " \t\n\r\f"
	var b strings.Builder
	inSpace := false
	for _, c := range text {
		if strings.ContainsRune(spaces, c) {
			if !inSpace {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(c)
	}
	return b.String()
}

// Plain returns a text for a terminal, or for programs that want no tree. A
// link has its address, whatever it is called.
func Plain(nodes []ContentNode) string {
	parts := make([]string, 0, len(nodes))
	for i, n := range nodes {
		switch n.Kind {
		case KindParagraph:
			parts = append(parts, plainInline(n.In))
		case KindPre:
			parts = append(parts, n.Text)
		case KindQuote:
			parts = append(parts, prefixed("> ", "> ", Plain(n.In)))
		case KindList, KindOrderedList:
			parts = append(parts, Plain(n.In))
		case KindItem:
			parts = append(parts, prefixed("- ", "  ", Plain(n.In)))
		case KindCut:
			parts = append(parts, "[...]")
		default:
			parts = append(parts, plainInline(nodes[i:i+1]))
		}
	}
	between := "\n\n"
	if len(nodes) > 0 && nodes[0].Kind == KindItem {
		between = "\n"
	}
	return strings.Join(parts, between)
}

// prefixed puts something before the first line and each further one.
func prefixed(first, further, text string) string {
	return first + strings.ReplaceAll(text, "\n", "\n"+further)
}

func plainInline(nodes []ContentNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Kind {
		case KindBreak:
			b.WriteString("\n")
		case KindMention:
			b.WriteString("@" + n.Username)
			if n.Host != "" {
				b.WriteString("@" + n.Host)
			}
		case KindTag:
			b.WriteString("#" + n.Text)
		case KindLink:
			if n.Text != "" {
				b.WriteString(n.Text + " (" + n.URL + ")")
			} else {
				b.WriteString(n.URL)
			}
		case KindRuby:
			b.WriteString(plainInline(n.In))
			if n.Text != "" {
				b.WriteString("(" + n.Text + ")")
			}
		default:
			b.WriteString(n.Text + plainInline(n.In))
		}
	}
	return b.String()
}
