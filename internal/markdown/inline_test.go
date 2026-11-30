package markdown

import (
	"reflect"
	"strings"
	"testing"
)

type inlineCase struct {
	name string
	src  string
	want []Inline
}

func checkInlineCases(t *testing.T, cases []inlineCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseInlines(tc.src); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parseInlines(%q) = %#v, want %#v", tc.src, got, tc.want)
			}
		})
	}
}

func inlineText(text string) Inline {
	return Inline{Kind: InlineText, Text: text}
}

func TestInlineCodeSpans(t *testing.T) {
	checkInlineCases(t, []inlineCase{
		{"plain span", "x `literal` y", []Inline{inlineText("x "), {Kind: InlineCode, Text: "literal"}, inlineText(" y")}},
		{"double ticks", "`` `x` ``", []Inline{{Kind: InlineCode, Text: "`x`"}}},
		{"long ticks", "`````a````b```c`d`````", []Inline{{Kind: InlineCode, Text: "a````b```c`d"}}},
		{"trim one space", "`  a  `", []Inline{{Kind: InlineCode, Text: " a "}}},
		{"single edge space", "`x `", []Inline{{Kind: InlineCode, Text: "x "}}},
		{"all spaces", "`    `", []Inline{{Kind: InlineCode, Text: "    "}}},
		{"line ending becomes space", "`a  \nb`", []Inline{{Kind: InlineCode, Text: "a   b"}}},
		{"literal content", "`**x** &lt; \\!`", []Inline{{Kind: InlineCode, Text: `**x** &lt; \!`}}},
		{"escaped first tick", "\\``x`", []Inline{inlineText("`"), {Kind: InlineCode, Text: "x"}}},
		{"closing run inside span", "`a\\`", []Inline{{Kind: InlineCode, Text: "a\\"}}},
		{"unmatched tick run", "``a `b`", []Inline{inlineText("``a "), {Kind: InlineCode, Text: "b"}}},
	})
}

func TestInlineEmphasis(t *testing.T) {
	strong := Inline{Kind: InlineStrong, Children: []Inline{inlineText("bold")}}
	emphasis := Inline{Kind: InlineEmphasis, Children: []Inline{inlineText("italic")}}
	strike := Inline{Kind: InlineStrike, Children: []Inline{inlineText("old")}}
	checkInlineCases(t, []inlineCase{
		{"strong", "**bold** __bold__", []Inline{strong, inlineText(" "), strong}},
		{"emphasis", "*italic* _italic_", []Inline{emphasis, inlineText(" "), emphasis}},
		{"strike", "~~old~~", []Inline{strike}},
		{"triple marks", "***bold*** ___bold___", []Inline{
			{Kind: InlineEmphasis, Children: []Inline{strong}}, inlineText(" "), {Kind: InlineEmphasis, Children: []Inline{strong}},
		}},
		{"split closer", "**keep *italic***", []Inline{{Kind: InlineStrong, Children: []Inline{inlineText("keep "), emphasis}}}},
		{"split opener", "***bold** keep*", []Inline{{Kind: InlineEmphasis, Children: []Inline{strong, inlineText(" keep")}}}},
		{"strike around emphasis", "~~*italic*~~", []Inline{{Kind: InlineStrike, Children: []Inline{emphasis}}}},
		{"emphasis around strike", "_~~old~~_", []Inline{{Kind: InlineEmphasis, Children: []Inline{strike}}}},
		{"nested strike", "~~was ~~old~~ text~~", []Inline{{Kind: InlineStrike, Children: []Inline{inlineText("was "), strike, inlineText(" text")}}}},
		{"identifier underscores", "some_name_a_b foo__bar__baz 变量_名称_后缀", []Inline{inlineText("some_name_a_b foo__bar__baz 变量_名称_后缀")}},
		{"unicode punctuation", "“_italic_”", []Inline{inlineText("“"), emphasis, inlineText("”")}},
		{"bad flanking", "x _ not emphasis _ ~~ open ~~~bad~~~", []Inline{inlineText("x _ not emphasis _ ~~ open ~~~bad~~~")}},
		{"rule of three", "a**b*c", []Inline{inlineText("a**b*c")}},
		{"rule of three exemption", "a***bold***c", []Inline{inlineText("a"), {Kind: InlineEmphasis, Children: []Inline{strong}}, inlineText("c")}},
		{"rule of three counts the original opener", "***bold**b**c", []Inline{
			{Kind: InlineEmphasis, Children: []Inline{strong, inlineText("b")}}, inlineText("*c"),
		}},
		{"rule of three rejects a partially used opener", "****bold** b**c", []Inline{inlineText("**"), strong, inlineText(" b**c")}},
	})
}

func TestInlineLinks(t *testing.T) {
	label := []Inline{inlineText("link")}
	checkInlineCases(t, []inlineCase{
		{"simple", "[link](../guide)", []Inline{{Kind: InlineLink, URL: "../guide", Children: label}}},
		{"empty", "[]()", []Inline{{Kind: InlineLink}}},
		{"nested parentheses", "[link](/a(b(c(d)))/end)", []Inline{{Kind: InlineLink, URL: "/a(b(c(d)))/end", Children: label}}},
		{"escaped parentheses", `[link](/a\(b\) "a \"title\"")`, []Inline{{Kind: InlineLink, URL: "/a(b)", Title: `a "title"`, Children: label}}},
		{"angle destination and single quote title", "[link](<a b&amp;c> 'A &amp; B')", []Inline{{Kind: InlineLink, URL: "a b&c", Title: "A & B", Children: label}}},
		{"parenthesized title", `[link](/path (a \(title\)))`, []Inline{{Kind: InlineLink, URL: "/path", Title: "a (title)", Children: label}}},
		{"empty destination with title", `[link](<> "title")`, []Inline{{Kind: InlineLink, Title: "title", Children: label}}},
		{"formatted label", "[**name** and `]` with [brackets]](/path)", []Inline{{
			Kind: InlineLink, URL: "/path", Children: []Inline{
				{Kind: InlineStrong, Children: []Inline{inlineText("name")}}, inlineText(" and "),
				{Kind: InlineCode, Text: "]"}, inlineText(" with [brackets]"),
			},
		}}},
		{"link nesting", "[outer [link](/inner)](/outer)", []Inline{inlineText("[outer "), {Kind: InlineLink, URL: "/inner", Children: label}, inlineText("](/outer)")}},
		{"link binds before emphasis", "*[link*](/path)", []Inline{inlineText("*"), {Kind: InlineLink, URL: "/path", Children: []Inline{inlineText("link*")}}}},
		{"autolink", "<https://example.com/?x=1&y=2>", []Inline{{Kind: InlineLink, URL: "https://example.com/?x=1&y=2", Children: []Inline{inlineText("https://example.com/?x=1&y=2")}}}},
		{"email", "<one+tag@example.com>", []Inline{{Kind: InlineLink, URL: "mailto:one+tag@example.com", Children: []Inline{inlineText("one+tag@example.com")}}}},
		{"scheme", "<a+b:scheme>", []Inline{{Kind: InlineLink, URL: "a+b:scheme", Children: []Inline{inlineText("a+b:scheme")}}}},
		{"autolink in link label", "[<https://example.com>](/outer)", []Inline{
			inlineText("["), {Kind: InlineLink, URL: "https://example.com", Children: []Inline{inlineText("https://example.com")}}, inlineText("](/outer)"),
		}},
		{"image alt", "![**bold** `code` [link](/more) ![nested](/inner)\n&amp; alt](image.png \"Title\")", []Inline{{
			Kind: InlineImage, Text: "bold code link nested & alt", URL: "image.png", Title: "Title",
		}}},
		{"image in link label", "[![icon](/icon)](/link)", []Inline{{
			Kind: InlineLink, URL: "/link", Children: []Inline{{Kind: InlineImage, Text: "icon", URL: "/icon"}},
		}}},
	})
}

func TestInlineEscapesAndBreaks(t *testing.T) {
	checkInlineCases(t, []inlineCase{
		{"soft and hard breaks", "a\nb \n c  \n\td\\\ne", []Inline{inlineText("a b c"), {Kind: InlineLineBreak}, inlineText("d"), {Kind: InlineLineBreak}, inlineText("e")}},
		{"escaped backslash", "a\\\\\nb", []Inline{inlineText("a\\ b")}},
		{"literal spaces after entity", "a&#32;\nb", []Inline{inlineText("a  b")}},
		{"punctuation escapes", `\*\?\>\<\_\$\&\~ \a \中`, []Inline{inlineText(`*?><_$&~ \a \中`)}},
		{"valid entities", `&lt;&amp;&gt; &quot;&apos; &copy; &NotEqualTilde; &#65; &#x1F600; &semi;`, []Inline{inlineText("<&> \"' © ≂̸ A 😀 ;")}},
		{"invalid entities", `&copy &notit; &#65abc; &#xGG; &ampwithoutsemicolon;`, []Inline{inlineText(`&copy &notit; &#65abc; &#xGG; &ampwithoutsemicolon;`)}},
		{"entity is literal after escape", `\&amp; &#42;literal&#42;`, []Inline{inlineText("&amp; *literal*")}},
	})
}

func TestInlineMalformed(t *testing.T) {
	for _, src := range []string{
		"[unfinished", "[label](unfinished", "[label](/a(b)", `[label](url "unfinished)`,
		"[label](<unclosed)", "[label](url title)", "![unclosed]", "**one *two", "stray ]~~~ `",
		"<http://contains space>", "<m:short>", "<bad@-domain.com>", "<b>raw tags</b>", "\xff\xfe",
	} {
		if got := parseInlines(src); !reflect.DeepEqual(got, []Inline{inlineText(src)}) {
			t.Errorf("parseInlines(%q) = %#v, want unchanged text", src, got)
		}
	}
}

func TestInlineLimits(t *testing.T) {
	var ticks strings.Builder
	for width := range 350 {
		ticks.WriteString(strings.Repeat("`", width+1))
		ticks.WriteByte(' ')
	}
	for _, src := range []string{ticks.String(), strings.Repeat("[label](dest", 12000), strings.Repeat("*word ", 16000), strings.Repeat("[", 12000)} {
		if got := parseInlines(src); len(got) != 1 || got[0].Kind != InlineText || got[0].Text != src {
			t.Errorf("unmatched runs of %d bytes changed text", len(src))
		}
	}
	markers := strings.Repeat("*", maxInlineDepth*8)
	if src := markers + "nested" + markers; !reflect.DeepEqual(parseInlines(src), []Inline{inlineText(src)}) {
		t.Error("over-limit emphasis did not preserve its source")
	}
	const deep = maxInlineDepth * 128
	if src := strings.Repeat("*a _b ", deep) + "x" + strings.Repeat(" c_ d*", deep); !reflect.DeepEqual(parseInlines(src), []Inline{inlineText(src)}) {
		t.Error("over-limit emphasis with adjacent text did not preserve its source")
	}
	markers = strings.Repeat("*", maxInlineDepth*2)
	if got := inlineTestDepth(parseInlines(markers + "<https://example.com>" + markers)); got > maxInlineDepth {
		t.Errorf("autolink depth = %d, want at most %d", got, maxInlineDepth)
	}
	image := strings.Repeat("![child ", maxInlineDepth*2) + "leaf" + strings.Repeat("](/image)", maxInlineDepth*2)
	if got := parseInlines(image); len(got) != 1 || got[0].Kind != InlineImage || !strings.Contains(got[0].Text, "leaf") {
		t.Errorf("deep image lost its label")
	}
}

func inlineTestDepth(nodes []Inline) int {
	depth := 0
	for _, node := range nodes {
		if len(node.Children) > 0 {
			depth = max(depth, 1+inlineTestDepth(node.Children))
		}
	}
	return depth
}
