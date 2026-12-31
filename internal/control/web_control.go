package control

import (
	"net/http"
)

// handleWebControlSurface serves the responsive mobile/tablet Web Control Surface at
// http://<IP>:47821/control, automatically rendering controls from Comp.ExposedParams
// alongside Broadcast TAKE/OFF Cue controls and Live Master Clock / Tap Tempo.
func (s *Server) handleWebControlSurface(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(webControlHTML))
}

const webControlHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1" />
<title>PVVVIUTLS — Control Surface</title>
<style>
  :root {
    --bg: #141416; --surface: #1e1e22; --control: #2c2c32; --border: #3a3a42;
    --text: #f3f3f5; --muted: #9ca3af; --accent: #60cdff; --danger: #f87171; --ok: #34d399;
  }
  * { box-sizing: border-box; font-family: "Segoe UI", system-ui, -apple-system, sans-serif; }
  body { margin: 0; background: var(--bg); color: var(--text); padding: 16px; max-width: 720px; margin-inline: auto; }
  header { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding-bottom: 12px; border-bottom: 1px solid var(--border); margin-bottom: 16px; }
  h1 { margin: 0; font-size: 16px; letter-spacing: 0.04em; }
  .mono { font-family: "Cascadia Mono", "Consolas", monospace; font-variant-numeric: tabular-nums; }
  .badge { padding: 4px 10px; border-radius: 6px; font-size: 12px; background: var(--control); border: 1px solid var(--border); color: var(--accent); }
  .badge.over { color: var(--danger); border-color: var(--danger); }
  .card { background: var(--surface); border: 1px solid var(--border); border-radius: 8px; padding: 14px; margin-bottom: 14px; }
  .card h2 { margin: 0 0 10px; font-size: 13px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); }
  .cue-row { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 10px; }
  button { height: 44px; border-radius: 6px; border: 1px solid var(--border); background: var(--control); color: var(--text); font-size: 14px; font-weight: 600; cursor: pointer; }
  button:active { transform: scale(0.98); }
  button.take { background: rgba(52, 211, 153, 0.18); border-color: var(--ok); color: var(--ok); }
  button.off { background: rgba(248, 113, 113, 0.18); border-color: var(--danger); color: var(--danger); }
  button.tap { border-color: var(--accent); color: var(--accent); }
  .param-row { display: flex; flex-direction: column; gap: 6px; padding: 10px 0; border-bottom: 1px solid rgba(255,255,255,0.06); }
  .param-row:last-child { border-bottom: none; }
  .param-head { display: flex; justify-content: space-between; font-size: 13px; color: var(--text); }
  input[type="text"], input[type="number"], select {
    width: 100%; height: 38px; padding: 0 10px; border-radius: 6px;
    border: 1px solid var(--border); background: var(--control); color: var(--text); font-size: 14px;
  }
  input[type="range"] { width: 100%; accent-color: var(--accent); }
  input[type="color"] { width: 56px; height: 36px; border: 1px solid var(--border); border-radius: 6px; background: var(--control); padding: 2px; }
  .empty { color: var(--muted); font-size: 13px; }
</style>
</head>
<body>
  <header>
    <h1>PVVVIUTLS CONTROL</h1>
    <div id="hud" class="badge mono">0.0ms / 16.6ms · 120.0 BPM</div>
  </header>

  <section class="card">
    <h2>Broadcast Cue &amp; Master Clock</h2>
    <div class="cue-row">
      <button class="take" onclick="sendCue('take')">TAKE</button>
      <button class="off" onclick="sendCue('off')">OFF</button>
      <button class="tap" onclick="tapTempo()">TAP BPM</button>
    </div>
    <div id="cueStatus" class="mono" style="margin-top:10px;font-size:12px;color:var(--muted)">Cue: idle</div>
  </section>

  <section class="card">
    <h2>Exposed Live Parameters</h2>
    <div id="params"><div class="empty">Loading exposed parameters...</div></div>
  </section>

<script>
async function rpc(method, params) {
  const res = await fetch('/rpc', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ method, params: params || {} })
  });
  const data = await res.json();
  if (!data.ok) throw new Error(data.error || 'rpc failed');
  return data.result;
}

async function sendCue(action) {
  const r = await rpc('cue.control', { action });
  document.getElementById('cueStatus').textContent = 'Cue: ' + r.state + ' · frame ' + r.frame;
}

async function tapTempo() {
  const c = await rpc('live.clock', { tap: true });
  updateHUD(c);
}

function updateHUD(c) {
  const el = document.getElementById('hud');
  el.textContent = (c.last_frame_ms || 0).toFixed(1) + 'ms / ' + (c.budget_ms || 16.6).toFixed(1) + 'ms · ' + (c.bpm || 120).toFixed(1) + ' BPM';
  el.classList.toggle('over', !!c.over_budget);
}

async function setExposed(id, kind, value) {
  await rpc('exposed.set', { id, kind, value });
}

async function loadParams() {
  const list = await rpc('exposed.list', {});
  const root = document.getElementById('params');
  root.innerHTML = '';
  if (!list || list.length === 0) {
    root.innerHTML = '<div class="empty">No parameters exposed yet. Click Expose to Live in Studio Inspector.</div>';
    return;
  }
  for (const ep of list) {
    const d = ep.descriptor;
    const row = document.createElement('div');
    row.className = 'param-row';
    const head = document.createElement('div');
    head.className = 'param-head';
    head.innerHTML = '<span>' + d.name + '</span><span class="mono" style="color:var(--muted)">' + d.type + '</span>';
    row.appendChild(head);

    if (d.type === 'string') {
      const inp = document.createElement('input');
      inp.type = 'text';
      inp.value = (d.default && d.default.string) || '';
      inp.onchange = () => setExposed(ep.id, 'string', inp.value);
      row.appendChild(inp);
    } else if (d.type === 'color') {
      const inp = document.createElement('input');
      inp.type = 'color';
      const c = (d.default && d.default.color) || { r: 0.38, g: 0.8, b: 1 };
      const hex = (v) => Math.max(0, Math.min(255, Math.round((v || 0) * 255))).toString(16).padStart(2, '0');
      inp.value = '#' + hex(c.r) + hex(c.g) + hex(c.b);
      inp.oninput = () => setExposed(ep.id, 'color', inp.value);
      row.appendChild(inp);
    } else if (d.type === 'trigger') {
      const btn = document.createElement('button');
      btn.textContent = 'Trigger ' + d.name;
      btn.onclick = () => setExposed(ep.id, 'trigger', Date.now());
      row.appendChild(btn);
    } else {
      const inp = document.createElement('input');
      inp.type = 'number';
      inp.step = d.step || 0.05;
      inp.value = (d.default && (d.default.float ?? d.default.int)) ?? 0;
      inp.onchange = () => setExposed(ep.id, d.type, parseFloat(inp.value));
      row.appendChild(inp);
    }
    root.appendChild(row);
  }
}

async function poll() {
  try {
    const c = await rpc('live.clock', {});
    updateHUD(c);
    const cue = await rpc('cue.control', { action: 'status' });
    document.getElementById('cueStatus').textContent = 'Cue: ' + cue.state + ' · frame ' + cue.frame;
  } catch (e) {}
}

loadParams();
setInterval(poll, 500);
</script>
</body>
</html>`
