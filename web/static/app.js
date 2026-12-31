(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  const rooms = document.getElementById('rooms'); if (!rooms || !window.live) return;
  let t; window.live.addEventListener('house', () => { clearTimeout(t); t = setTimeout(async () => { if (rooms.contains(document.activeElement)) return; const d = new DOMParser().parseFromString(await (await fetch('/app')).text(), 'text/html').getElementById('rooms'); if (d) { rooms.innerHTML = d.innerHTML; rooms.querySelectorAll('[data-submit]').forEach(s => s.onchange = () => s.form.submit()); } }, 500); });
})();
(() => {
  const spk = document.getElementById('spk'); if (!spk) return;
  const $ = id => document.getElementById(id), mic = $('smic'), wake = $('swake'), what = $('what'), from = $('from'), net = $('net'), sound = $('sound');
  let cfg = { volume: 60, wake: '', lang: 'en-US' }, seen = new Set(), busy = false;
  const tick = () => { const d = new Date(); $('now').textContent = d.toTimeString().slice(0, 5); $('day').textContent = d.toLocaleDateString(cfg.lang, { weekday: 'long', day: 'numeric', month: 'long' }); }; tick(); setInterval(tick, 1000);
  const show = (who, t) => { from.textContent = who; what.textContent = t; };
  const speak = t => new Promise(done => { if (!window.speechSynthesis || !cfg.volume) return done(); const u = new SpeechSynthesisUtterance(t.replace(/https?:\S+/g, '')); u.lang = cfg.lang; u.volume = cfg.volume / 100; u.onend = u.onerror = () => done(); speechSynthesis.speak(u); setTimeout(done, 2000 + t.length * 120); });
  const chime = () => { try { const c = new AudioContext(), g = c.createGain(); g.gain.value = cfg.volume / 250; g.connect(c.destination); [0, .3, .6, 1.2, 1.5, 1.8].forEach(x => { const o = c.createOscillator(); o.frequency.value = 880; o.connect(g); o.start(c.currentTime + x); o.stop(c.currentTime + x + .15); }); setTimeout(() => c.close(), 2600); } catch {} };
  const post = (p, b) => fetch(p, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(b) });
  const queue = []; const play = async () => { if (busy) return; busy = true; while (queue.length) { const m = queue.shift(); show(m.kind === 'ring' ? '' : 'From ' + m.origin, m.text); if (m.kind === 'ring') { spk.classList.add('ringing'); chime(); await new Promise(r => setTimeout(r, 2200)); } if (!m.silent) await speak(m.text); spk.classList.remove('ringing'); } busy = false; };
  const pull = async () => {
    try {
      const r = await fetch('/device/pending'); if (r.status === 401) { location.reload(); return; }
      cfg = await r.json(); net.textContent = ''; $('sroom').textContent = cfg.room; $('sname').textContent = cfg.name; $('sword').textContent = cfg.wake; wake.closest('label').hidden = !cfg.wake;
      const fresh = cfg.messages.filter(m => !seen.has(m.id)); fresh.forEach(m => { seen.add(m.id); queue.push(m); }); if (cfg.messages.length) await post('/device/ack', { ids: cfg.messages.map(m => m.id) }); play();
    } catch { net.textContent = 'No connection'; }
  };
  const es = new EventSource('/device/stream'); es.addEventListener('wake', pull); es.onopen = pull; setInterval(pull, 30000); pull();
  const ask = async t => {
    if (!(t = t.trim())) return; show('You said', t);
    try { const d = await (await post('/device/say', { text: t })).json(); if (d.volume !== undefined) cfg.volume = d.volume; show(t, d.reply || d.error); await speak(d.reply || d.error); } catch { show('', 'The server cannot be reached.'); }
  };
  $('stype').onsubmit = e => { e.preventDefault(); const b = e.target.elements.text, t = b.value; b.value = ''; ask(t); };
  if (navigator.userActivation && !navigator.userActivation.hasBeenActive) { sound.hidden = false; const go = () => { sound.hidden = true; navigator.wakeLock?.request('screen').catch(() => {}); if (window.speechSynthesis) speechSynthesis.speak(new SpeechSynthesisUtterance('')); }; document.addEventListener('click', go, { once: true }); document.addEventListener('keydown', go, { once: true }); }
  document.addEventListener('visibilitychange', () => { if (!document.hidden) navigator.wakeLock?.request('screen').catch(() => {}); });
  const Rec = window.SpeechRecognition || window.webkitSpeechRecognition; if (!Rec) { mic.disabled = wake.disabled = true; mic.title = 'This browser has no speech recognition'; return; }
  let rec = null, always = false, armed = 0;
  const stop = () => { always = false; const r = rec; rec = null; r?.stop(); mic.classList.remove('on'); };
  const listen = cont => {
    stop(); always = cont; const r = rec = new Rec(); r.lang = cfg.lang; r.continuous = cont; r.interimResults = !cont;
    r.onresult = e => {
      const x = e.results[e.results.length - 1], t = x[0].transcript; if (window.speechSynthesis?.speaking) return;
      if (!x.isFinal) { show('Listening', t); return; } if (!cont) return ask(t);
      const w = cfg.wake, i = w ? t.toLowerCase().indexOf(w) : -1, rest = i < 0 ? '' : t.slice(i + w.length).replace(/^[\s,.!?]+/, '');
      if (rest) { armed = 0; ask(rest); } else if (i >= 0) { armed = Date.now() + 8000; show('Listening', '…'); } else if (armed > Date.now()) { armed = 0; ask(t); }
    };
    r.onerror = e => { if (e.error === 'not-allowed' || e.error === 'service-not-allowed') { stop(); wake.checked = false; show('', 'The microphone is blocked in this browser.'); } };
    r.onend = () => { if (rec !== r) return; if (always) setTimeout(() => { if (rec === r) r.start(); }, 400); else { rec = null; mic.classList.remove('on'); if (localStorage.getItem('swake') === 'true') { wake.checked = true; listen(true); } } };
    r.start(); if (!cont) { mic.classList.add('on'); show('Listening', '…'); }
  };
  mic.onclick = () => { if (mic.classList.contains('on')) stop(); else listen(false); };
  wake.onchange = () => { localStorage.setItem('swake', wake.checked); if (wake.checked) listen(true); else stop(); };
  if (localStorage.getItem('swake') === 'true') { wake.checked = true; listen(true); }
})();
