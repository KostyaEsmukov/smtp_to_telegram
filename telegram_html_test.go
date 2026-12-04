package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/smtp"
	"strings"
	"testing"
)

func TestTelegramHTMLConversion(t *testing.T) {
	source := `<html><head><style>body {color:red}</style></head><body>
<h2>Memory &amp; pressure</h2><p><strong>Summary</strong><br>Usage &lt; 10%</p>
<p><a href="https://grafana.example/view?a=1&amp;b=2">View alert</a></p>
<ul><li><em>Critical</em></li></ul><script>alert(1)</script>
<a href="javascript:alert(1)">Unsafe link</a></body></html>`
	got := TelegramHTML(source)
	for _, want := range []string{"<b>Memory &amp; pressure</b>", "<b>Summary</b>\nUsage &lt; 10%", `<a href="https://grafana.example/view?a=1&amp;b=2">View alert</a>`, "• <i>Critical</i>", "Unsafe link"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	for _, unwanted := range []string{"<p>", "<html>", "color:red", "alert(1)", "javascript:"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %q in %q", unwanted, got)
		}
	}
}

func TestTelegramHTMLMalformedAndUnsupportedMarkup(t *testing.T) {
	for _, test := range []struct{ source, want string }{
		{`<b>unclosed &amp; escaped`, `<b>unclosed &amp; escaped</b>`},
		{`<span style="font-size:99px">text<img src="https://example.com/pixel" onerror="bad()"></span>`, `text`},
		{`<a href="http:///missing-host">link</a>`, `link`},
		{`<a href="mailto:admin@example.com">Email</a>`, `<a href="mailto:admin@example.com">Email</a>`},
	} {
		if got := TelegramHTML(test.source); got != test.want {
			t.Errorf("source=%q: got %q, want %q", test.source, got, test.want)
		}
	}
}

func TestTelegramHTMLMetadataAndLimits(t *testing.T) {
	config := makeTelegramConfig()
	config.messageHTML = true
	got := FormatTelegramHTML("<sender>", "to&test", "<alert>", "<b>HTML</b>", "plain", "file<&>", config)
	for _, want := range []string{"&lt;sender&gt;", "to&amp;test", "<b>&lt;alert&gt;</b>", "<b>HTML</b>", "file&lt;&amp;&gt;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if got := FormatTelegramHTML("from", "to", "subject", "<b>"+strings.Repeat("😀", 2500)+"</b>", "plain", "", config); got != "" {
		t.Fatal("oversized HTML should use the existing plain preview")
	}
	if got := FormatTelegramHTML("from", "to", "subject", "", "<plain> *literal*", "", config); got != "" {
		t.Fatal("plain mail should keep its literal text")
	}
	config.messageHTML = false
	if got := FormatTelegramHTML("from", "to", "subject", "<b>HTML</b>", "plain", "", config); got != "" {
		t.Fatal("HTML formatting must be opt-in")
	}
}

func TestTelegramHTMLLongNamedLink(t *testing.T) {
	config := makeTelegramConfig()
	config.messageHTML = true
	link := "https://grafana.example/alerting/silence/new?alertmanager=grafana&matcher=__alert_rule_uid__%3Dmemory-pressure&matcher=host%3Dserver&matcher=instance%3Dhost.docker.internal%3A9100&matcher=job%3Dnode&matcher=severity%3Dcritical&orgId=1"
	want := `<a href="` + strings.ReplaceAll(link, "&", "&amp;") + `">Silence alert</a>`
	got := FormatTelegramHTML("from", "to", "subject", "<p>"+want+"</p>", "Silence alert ("+link+")", "", config)
	if !strings.Contains(got, want) {
		t.Fatalf("named link or query parameters changed: %q", got)
	}
}

func TestTelegramHTMLSMTPDelivery(t *testing.T) {
	config := makeTelegramConfig()
	config.messageHTML = true
	config.telegramChatIds = "42"
	var mode, message string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		mode, message = r.Form.Get("parse_mode"), r.Form.Get("text")
		io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer server.Close()
	config.telegramApiPrefix = server.URL + "/"
	daemon := startSmtp(makeSmtpConfig(), config)
	defer daemon.Shutdown()
	mail := "Subject: Alert <critical>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=test\r\n\r\n" +
		"--test\r\nContent-Type: text/plain\r\n\r\n*Summary* (https://example.com)\r\n" +
		"--test\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n<p><b>Summary</b></p><a href=\"https://example.com\">View alert</a>\r\n--test--\r\n"
	if err := smtp.SendMail(makeSmtpConfig().smtpListen, nil, "from@test", []string{"to@test"}, []byte(mail)); err != nil {
		t.Fatal(err)
	}
	if mode != "HTML" || !strings.Contains(message, "<b>Summary</b>") || !strings.Contains(message, `<a href="https://example.com">View alert</a>`) || !strings.Contains(message, "<b>Alert &lt;critical&gt;</b>") {
		t.Fatalf("unexpected Telegram payload: mode=%q message=%q", mode, message)
	}
}
