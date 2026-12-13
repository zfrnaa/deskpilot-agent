package notify

import (
	"fmt"
	"strings"
)

// ShowBentoNotification displays a native floating Bento-styled popup card in the bottom-right corner.
func ShowBentoNotification(title, body, actionCommand string) error {
	return showNativeBento(title, body, actionCommand)
}

// ShowBentoNotificationBlocking displays the native Bento popup and waits until it is closed or times out.
func ShowBentoNotificationBlocking(title, body, actionCommand string) error {
	return showNativeBentoBlocking(title, body, actionCommand)
}

func buildBentoHTA(title, body, actionCommand string) string {
	openButtonHTML := ""
	if actionCommand != "" {
		openButtonHTML = `<button class="btn-open" onclick="openDashboard()">Open Dashboard [1]</button>`
	}

	// HTML template matching the approved Bento / Catppuccin design tokens
	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>DeskPilot Alert</title>
<hta:application 
    id="deskpilotToast" 
    applicationname="DeskPilotToast" 
    border="none" 
    caption="no" 
    showintaskbar="no" 
    singleinstance="yes" 
    sysmenu="no" 
    windowstate="normal" 
    scroll="no"
/>
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; font-family: 'Segoe UI Variable Text', 'Segoe UI', -apple-system, sans-serif; user-select: none; }
  html, body {
    width: 320px;
    height: 160px;
    background: #161b22;
    overflow: hidden;
  }
  .bento-card {
    width: 320px;
    height: 160px;
    margin: 0;
    background: #161b22;
    border: none;
    border-radius: 12px;
    padding: 14px 16px;
    color: #c9d1d9;
  }
  .header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 6px;
  }
  .brand {
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.5px;
    color: #f69d50;
    font-family: 'JetBrains Mono', Consolas, monospace;
    text-transform: uppercase;
  }
  .time-tag {
    font-size: 10px;
    color: #8b949e;
    font-family: 'JetBrains Mono', Consolas, monospace;
  }
  .title {
    font-size: 13px;
    font-weight: 600;
    color: #ffea79;
    margin-bottom: 4px;
  }
  .body-text {
    font-size: 11px;
    line-height: 1.4;
    color: #8b949e;
    margin-bottom: 12px;
    height: 34px;
    overflow: hidden;
  }
  .actions {
    display: flex;
    gap: 8px;
  }
  .btn-open {
    flex: 1;
    background: #f69d50;
    color: #0d1117;
    font-weight: 700;
    font-size: 11px;
    border: 1px solid rgba(255,255,255,0.1);
    padding: 6px 10px;
    border-radius: 5px;
    cursor: pointer;
    font-family: 'JetBrains Mono', Consolas, monospace;
  }
  .btn-dismiss {
    background: transparent;
    color: #8b949e;
    font-size: 11px;
    border: 1px solid #30363d;
    padding: 6px 12px;
    border-radius: 5px;
    cursor: pointer;
    font-family: 'JetBrains Mono', Consolas, monospace;
  }
</style>
<script>
  var timer = null;
  function init() {
    var width = 320;
    var height = 160;
    window.resizeTo(width, height);
    var x = window.screen.availWidth - width - 16;
    var y = window.screen.availHeight - height - 16;
    window.moveTo(x, y);
    // Auto-dismiss after 8 seconds
    timer = setTimeout(function() { window.close(); }, 8000);
  }
  function openDashboard() {
    clearTimeout(timer);
    var cmd = "%s";
    if (cmd) {
      var shell = new ActiveXObject("WScript.Shell");
      shell.Run(cmd);
    }
    window.close();
  }
  function dismiss() {
    clearTimeout(timer);
    window.close();
  }
</script>
</head>
<body onload="init()">
  <div class="bento-card">
    <div class="header">
      <div class="brand">DESKPILOT</div>
      <div class="time-tag">just now</div>
    </div>
    <div class="title">%s</div>
    <div class="body-text">%s</div>
    <div class="actions">
      %s
      <button class="btn-dismiss" onclick="dismiss()">Dismiss</button>
    </div>
  </div>
</body>
</html>`, escapeJSString(actionCommand), escapeHTML(title), escapeHTML(body), openButtonHTML)
}

func escapeJSString(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\'':
			b.WriteString(`\'`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '<':
			b.WriteString(`\u003c`)
		case '>':
			b.WriteString(`\u003e`)
		case '&':
			b.WriteString(`\u0026`)
		case '\u2028':
			b.WriteString(`\u2028`)
		case '\u2029':
			b.WriteString(`\u2029`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, `'`, "&#39;")
	return s
}
