package main

import (
	"html"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf16"

	xhtml "golang.org/x/net/html"
)

// Email layouts and CSS are not supported by Telegram's HTML subset.
func TelegramHTML(source string) string {
	doc, err := xhtml.Parse(strings.NewReader(source))
	if err != nil {
		return ""
	}
	var out strings.Builder
	var walk func(*xhtml.Node, bool)
	walk = func(n *xhtml.Node, pre bool) {
		if n.Type == xhtml.TextNode {
			text := n.Data
			if !pre {
				var normalized strings.Builder
				space := false
				for _, r := range text {
					if unicode.IsSpace(r) {
						if !space {
							normalized.WriteByte(' ')
						}
						space = true
					} else {
						normalized.WriteRune(r)
						space = false
					}
				}
				text = normalized.String()
			}
			out.WriteString(html.EscapeString(text))
			return
		}
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "head", "script", "style", "title", "template":
				return
			case "br":
				out.WriteByte('\n')
				return
			}
		}
		tag := ""
		switch n.Data {
		case "b", "strong", "h1", "h2", "h3", "h4", "h5", "h6":
			tag = "b"
		case "i", "em":
			tag = "i"
		case "u", "ins":
			tag = "u"
		case "s", "strike", "del":
			tag = "s"
		case "a":
			for _, attr := range n.Attr {
				if attr.Key == "href" {
					u, err := url.Parse(attr.Val)
					if err == nil && (((u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "") || (u.Scheme == "mailto" && u.Opaque != "")) {
						tag = "a"
						out.WriteString(`<a href="` + html.EscapeString(attr.Val) + `">`)
					}
					break
				}
			}
		}
		block := false
		switch n.Data {
		case "p", "div", "tr", "ul", "ol", "li", "pre", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
			block = true
		}
		if block {
			out.WriteByte('\n')
		}
		if n.Data == "li" {
			out.WriteString("• ")
		}
		if tag != "" && tag != "a" {
			out.WriteString("<" + tag + ">")
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, pre || n.Data == "pre")
		}
		if tag != "" {
			out.WriteString("</" + tag + ">")
		}
		if block {
			out.WriteByte('\n')
		}
		if n.Data == "td" || n.Data == "th" {
			out.WriteString("  ")
		}
	}
	walk(doc, false)
	lines := strings.Split(out.String(), "\n")
	var compact []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" || (len(compact) > 0 && compact[len(compact)-1] != "") {
			compact = append(compact, line)
		}
	}
	return strings.TrimSpace(strings.Join(compact, "\n"))
}

func FormatTelegramHTML(from, to, subject, bodyHTML, bodyText, details string, config *TelegramConfig) string {
	if !config.messageHTML || bodyHTML == "" {
		return ""
	}
	body := html.EscapeString(strings.TrimSpace(bodyText))
	if converted := TelegramHTML(bodyHTML); converted != "" {
		body = converted
	}
	message := strings.TrimSpace(strings.NewReplacer(
		`\n`, "\n",
		"{from}", html.EscapeString(from),
		"{to}", html.EscapeString(to),
		"{subject}", "<b>"+html.EscapeString(subject)+"</b>",
		"{body}", body,
		"{attachments_details}", html.EscapeString(details),
	).Replace(html.EscapeString(config.messageTemplate)))
	// Fall back to the existing plain preview instead of cutting through HTML tags.
	limit := min(config.messageLengthToSendAsFile, 4096)
	if len(utf16.Encode([]rune(message))) > int(limit) {
		return ""
	}
	return message
}
