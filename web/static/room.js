(() => {
  const room = document.getElementById('room'); if (!room) return;
  const $ = id => document.getElementById(id), d = room.dataset, base = '/app/interviews/' + d.interview, q = d.question;
  const field = $('text'), saved = $('saved'), form = $('answerform');
  let used = +d.used, running = d.running === '1', last = Date.now();
  const show = () => {
    const s = Math.floor(used), t = $('time');
    t.firstChild.textContent = Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0');
    const over = s > +d.secs; t.classList.toggle('over', over); $('track').classList.toggle('over', over);
    $('track').firstElementChild.style.width = Math.min(100, s * 100 / d.secs) + '%';
  };
  show();
  setInterval(() => { const n = Date.now(); if (running) used += (n - last) / 1000; last = n; show(); }, 500);
  if (!field) return;

  // the text is kept on the server and, until that worked, also in this browser
  const key = 'draft-' + q, kept = localStorage.getItem(key);
  if (kept && kept.length > field.value.length) field.value = kept;
  let sent = null, timer, leaving = false;
  const post = (path, body) => fetch(path, { method: 'POST', body });
  const save = async () => {
    if (leaving) return;
    const text = field.value;
    try {
      const r = await post(base + '/draft', new URLSearchParams({ q, text }));
      if (!r.ok) throw 0;
      const a = await r.json();
      if (!a.current && !leaving) { leaving = true; localStorage.removeItem(key); location.reload(); return; } // answered in another tab
      if (text !== sent) saved.textContent = 'Saved.';
      sent = text; if (field.value === text) localStorage.removeItem(key);
      document.body.classList.remove('offline');
    } catch { saved.textContent = 'No connection. Your text is kept in this browser and sent again by itself.'; document.body.classList.add('offline'); }
  };
  const changed = () => { try { localStorage.setItem(key, field.value); } catch { /* storage may be full or blocked */ } clearTimeout(timer); timer = setTimeout(save, 1200); };
  field.addEventListener('input', changed);
  setInterval(save, 15000);
  const talk = window.dictation($('dictate'), field, d.lang, () => { $('source').value = 'speech'; changed(); });

  // recording: small pieces go to the server while you speak
  const rec = $('record'); let media = null, stream = null, take = 0, begun = 0, chain = Promise.resolve(), part = 0, stopped = null, failed = '';
  const sleep = ms => new Promise(r => setTimeout(r, ms));
  const send = blob => {
    const n = part++, secs = Math.round((Date.now() - begun) / 1000), id = take;
    chain = chain.then(async () => {
      for (;;) {
        let r;
        try { r = await fetch('/app/takes/' + id + '/parts/' + n + '?secs=' + secs, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: blob }); } catch { r = null; }
        if (r?.ok) { document.body.classList.remove('offline'); return; }
        if (r && r.status < 500) { failed = 'The recording could not be saved.'; return; }
        saved.textContent = 'No connection. The recording waits in this page and is sent again.'; document.body.classList.add('offline'); await sleep(2500);
      }
    });
  };
  const level = () => {
    const x = new (window.AudioContext || window.webkitAudioContext)(), a = x.createAnalyser(), buf = new Uint8Array(256);
    x.createMediaStreamSource(stream).connect(a);
    const draw = () => { if (!media) { x.close(); return; } a.getByteTimeDomainData(buf); let m = 0; for (const v of buf) m = Math.max(m, Math.abs(v - 128)); $('meter').firstElementChild.style.width = Math.min(100, m * 1.4) + '%'; requestAnimationFrame(draw); };
    draw();
  };
  const start = async () => {
    if (!d.consent) { const c = $('consent'); c.open = true; c.scrollIntoView({ behavior: 'smooth', block: 'center' }); return; }
    try { stream = await navigator.mediaDevices.getUserMedia({ audio: true }); } catch { saved.textContent = 'The browser did not allow the microphone. You can type your answer.'; return; }
    const mime = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find(m => MediaRecorder.isTypeSupported(m)) || '';
    const r = await post(base + '/takes', new URLSearchParams({ q, mime })).catch(() => null), a = r && await r.json().catch(() => null);
    if (!r?.ok) { stream.getTracks().forEach(t => t.stop()); saved.textContent = a?.error || 'The recording could not start.'; return; }
    take = a.id; part = 0; begun = Date.now();
    media = new MediaRecorder(stream, { mimeType: mime, audioBitsPerSecond: 32000 });
    media.ondataavailable = e => { if (e.data.size) send(e.data); };
    stopped = new Promise(ok => { media.onstop = ok; });
    media.start(3000); room.classList.add('recording'); rec.lastElementChild.textContent = 'Stop recording'; level();
  };
  const stop = async () => {
    if (!media) return;
    media.stop(); await stopped; media = null; stream.getTracks().forEach(t => t.stop());
    room.classList.remove('recording'); rec.lastElementChild.textContent = 'Record again';
    saved.textContent = 'Sending the recording…'; await chain;
    await post('/app/takes/' + take + '/end', new URLSearchParams({ secs: Math.round((Date.now() - begun) / 1000) })).catch(() => null);
    saved.textContent = failed || 'Recording saved.';
  };
  if (navigator.mediaDevices?.getUserMedia && window.MediaRecorder) { rec.hidden = false; rec.onclick = () => media ? stop() : start(); }

  form.addEventListener('submit', async e => {
    e.preventDefault(); if (leaving) return;
    talk.stop(); const b = form.querySelector('.push'); b.disabled = true;
    await stop(); leaving = true; clearTimeout(timer); localStorage.removeItem(key); form.submit();
  });
  document.querySelectorAll('form[data-draft]').forEach(f => f.addEventListener('submit', async e => { e.preventDefault(); await stop(); await save(); if (!leaving) { leaving = true; f.submit(); } }));
  addEventListener('beforeunload', e => { if (media && !leaving) e.preventDefault(); });

  // the browser can read the question aloud
  if (window.speechSynthesis) {
    const say = () => { speechSynthesis.cancel(); const u = new SpeechSynthesisUtterance($('ask').textContent); u.lang = d.lang; speechSynthesis.speak(u); };
    $('speak').hidden = false; $('speak').onclick = () => { say(); post(base + '/repeat').catch(() => null); };
    const auto = $('auto'); $('autowrap').hidden = false; auto.checked = localStorage.getItem('read-aloud') === '1';
    auto.onchange = () => { localStorage.setItem('read-aloud', auto.checked ? '1' : '0'); if (!auto.checked) speechSynthesis.cancel(); };
    if (auto.checked && !field.value) say();
  }
})();
