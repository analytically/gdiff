package session

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/analytically/gdiff/core/config"
)

const reviewTokenCookie = "gdiff_review_token"

// ReviewURL builds the browser URL for viewing sessionID, attaching a one-time
// query token (exchanged into an HttpOnly cookie on first load) when auth is enabled.
func (d *Daemon) ReviewURL(sessionID string) string {
	u := fmt.Sprintf("%s/review/%s", d.cfg.HTTPOrigin, url.PathEscape(sessionID))
	if d.token != "" {
		u += "?token=" + url.QueryEscape(d.token)
	}
	return u
}

func (d *Daemon) authorizeReviewRequest(w http.ResponseWriter, r *http.Request, cleanPath string) (ok bool, redirected bool) {
	if d.token == "" {
		return true, false
	}
	if qTok := r.URL.Query().Get("token"); qTok != "" {
		if subtle.ConstantTimeCompare([]byte(qTok), []byte(d.token)) == 1 {
			http.SetCookie(w, &http.Cookie{
				Name:     reviewTokenCookie,
				Value:    d.token,
				Path:     "/review/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			http.Redirect(w, r, cleanPath, http.StatusSeeOther)
			return true, true
		}
		return false, false
	}
	if auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); auth != "" {
		if subtle.ConstantTimeCompare([]byte(auth), []byte(d.token)) == 1 {
			return true, false
		}
	}
	if c, err := r.Cookie(reviewTokenCookie); err == nil {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(d.token)) == 1 {
			return true, false
		}
	}
	return false, false
}

func (d *Daemon) handleReviewPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'")

	id := strings.TrimPrefix(r.URL.Path, "/review/")
	id = strings.Trim(id, "/")
	cleanPath := "/review/" + id

	authOK, redirected := d.authorizeReviewRequest(w, r, cleanPath)
	if !authOK {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if redirected {
		return
	}
	if !config.IsValidSessionID(id) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!doctype html><html><body style="background:#0d1117;color:#c9d1d9;font-family:system-ui;padding:2rem"><h1>gdiff</h1><p>No active review sessions.</p></body></html>`))
		return
	}

	d.mu.RLock()
	var info SessionInfo
	var found bool
	if ls, ok := d.sessions[id]; ok && ls.info != nil {
		info = cloneSessionInfo(ls.info)
		found = true
	}
	d.mu.RUnlock()

	if !found {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!doctype html><html><body style="background:#0d1117;color:#c9d1d9;font-family:system-ui;padding:2rem"><h1>gdiff</h1><p>No active review sessions.</p></body></html>`))
		return
	}

	payload, _ := json.Marshal(&info)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = reviewPageTmpl.Execute(w, struct {
		Title   string
		Payload template.JS
	}{
		Title:   info.Title,
		Payload: template.JS(payload),
	})
}

var reviewPageTmpl = template.Must(template.New("review").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>gdiff — {{.Title}}</title>
<style>
  :root { color-scheme: dark; --bg:#0d1117; --panel:#161b22; --border:#21262d; --fg:#c9d1d9; --muted:#8b949e; --add:#12261e; --add-fg:#3fb950; --del:#2c1618; --del-fg:#f85149; --accent:#58a6ff; }
  * { box-sizing: border-box; }
  body { margin:0; background:var(--bg); color:var(--fg); font:13px/1.45 ui-monospace,SFMono-Regular,Menlo,monospace; display:flex; flex-direction:column; height:100vh; }
  header { background:var(--panel); border-bottom:1px solid var(--border); padding:8px 14px; display:flex; gap:12px; align-items:center; }
  header .brand { background:var(--accent); color:#0d1117; font-weight:700; padding:1px 7px; border-radius:4px; }
  header .spacer { flex:1; }
  main { flex:1; display:flex; min-height:0; }
  aside { width:280px; border-right:1px solid var(--border); background:#010409; overflow:auto; padding:6px 0; }
  aside a { display:flex; gap:8px; padding:5px 12px; color:var(--fg); text-decoration:none; border-left:2px solid transparent; }
  aside a:hover { background:var(--panel); }
  aside .add { color:var(--add-fg); margin-left:auto; }
  aside .del { color:var(--del-fg); }
  section { flex:1; overflow:auto; padding:12px 16px; }
  .file { border:1px solid var(--border); border-radius:6px; margin-bottom:16px; overflow:hidden; }
  .file-hdr { background:var(--panel); padding:7px 12px; display:flex; gap:10px; border-bottom:1px solid var(--border); font-weight:600; }
  .file-hdr label { margin-left:auto; color:var(--muted); font-weight:400; cursor:pointer; }
  pre { margin:0; padding:0; overflow:auto; }
  .ln { padding:0 10px; white-space:pre; }
  .ln.add { background:var(--add); }
  .ln.del { background:var(--del); }
  .ln.hunk { color:var(--accent); background:#121d2f; }
  .note { background:#13233a; border-left:3px solid var(--accent); padding:6px 10px; margin:4px 10px; border-radius:3px; }
</style>
</head>
<body>
<header>
  <span class="brand">gdiff</span>
  <span id="title"></span>
  <span class="spacer"></span>
  <span id="stats" style="color:var(--muted)"></span>
</header>
<main>
  <aside id="sidebar"></aside>
  <section id="stream"></section>
</main>
<script>
const data = {{.Payload}};
document.getElementById('title').textContent = data.source || data.repo || data.sessionId;
const sidebar = document.getElementById('sidebar');
const stream = document.getElementById('stream');
const files = data.files || [];
let totalA = 0, totalD = 0;
files.forEach((f, idx) => {
  totalA += f.added || 0;
  totalD += f.deleted || 0;
  const a = document.createElement('a');
  a.href = '#f-' + idx;
  a.innerHTML = '<span>' + esc(f.status || 'M') + '</span><span>' + esc(f.path) + '</span>' +
    (f.added ? '<span class="add">+' + f.added + '</span>' : '') +
    (f.deleted ? '<span class="del">-' + f.deleted + '</span>' : '');
  sidebar.appendChild(a);

  const card = document.createElement('div');
  card.className = 'file';
  card.id = 'f-' + idx;
  card.innerHTML = '<div class="file-hdr"><span>' + esc(f.status || 'M') + ' ' + esc(f.path) + '</span><label><input type="checkbox" /> Viewed</label></div>';
  const pre = document.createElement('pre');
  const lines = (f.patch || (f.binary ? 'Binary file' : 'Patch unavailable in this snapshot. Open the file in gdiff to review it.')).split('\n');
  lines.forEach(line => {
    const div = document.createElement('div');
    div.className = 'ln' + (line.startsWith('@@') ? ' hunk' : line.startsWith('+') && !line.startsWith('+++') ? ' add' : line.startsWith('-') && !line.startsWith('---') ? ' del' : '');
    div.textContent = line;
    pre.appendChild(div);
  });
  card.appendChild(pre);
  (data.comments || []).filter(c => c.filePath === f.path).forEach(c => {
    const n = document.createElement('div');
    n.className = 'note';
    n.textContent = (c.author ? c.author + ': ' : '') + c.summary + (c.rationale ? ' — ' + c.rationale : '');
    card.appendChild(n);
  });
  stream.appendChild(card);
});
document.getElementById('stats').textContent = files.length + ' files  +' + totalA + ' -' + totalD;
function esc(s) { return String(s).replace(/[&<>]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;'}[c])); }
</script>
</body>
</html>
`))
