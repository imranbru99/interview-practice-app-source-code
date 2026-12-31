(() => {
  const root = () => document.getElementById('mock'); if (!root()) return;
  const id = root().dataset.mock, path = '/app/mock/' + id;
  let skew = 0, talk = { stop() {} }, busy = false, again = false;
  const setup = () => {
    const t = root().querySelector('.time'); if (t) skew = +t.dataset.now - Date.now() / 1000;
    const f = document.getElementById('livetext'); if (!f || f.dataset.on) return;
    f.dataset.on = 1; let timer, last = f.value, lead = 0;
    const send = () => { last = f.value; lead = Date.now(); fetch('/app/interviews/' + id + '/draft', { method: 'POST', body: new URLSearchParams({ q: f.form.q.value, text: f.value }) }).then(r => document.body.classList.toggle('offline', !r.ok)).catch(() => document.body.classList.add('offline')); };
    const later = () => { clearTimeout(timer); timer = setTimeout(send, Date.now() - lead > 500 ? 0 : 500); };
    f.addEventListener('input', later);
    const beat = setInterval(() => { if (!f.isConnected) clearInterval(beat); else send(); }, 15000);
    talk = window.dictation(document.getElementById('dictate'), f, root().dataset.lang, later);
  };
  const swap = async () => {
    if (busy) { again = true; return; } busy = true;
    try {
      const r = await fetch(path, { cache: 'no-store' });
      if (r.redirected && !r.url.includes(path)) { location.href = r.url; return; }
      if (r.status === 404) { location.href = '/app/mocks'; return; }
      const fresh = new DOMParser().parseFromString(await r.text(), 'text/html').getElementById('mock'); if (!fresh) return;
      const old = document.getElementById('livetext'), neu = fresh.querySelector('#livetext');
      if (old && neu && old.form.q.value === neu.form.q.value) { // same question: only the state around the text changes
        const a = root().querySelector('.presence'), b = fresh.querySelector('.presence'); if (a && b) a.replaceWith(document.importNode(b, true)); return;
      }
      talk.stop(); talk = { stop() {} };
      const own = document.getElementById('own')?.value, act = document.activeElement, open = act?.closest?.('form[data-score]'), at = act?.name;
      const notes = {}; root().querySelectorAll('form[data-score]').forEach(f => { if (f.dataset.dirty) notes[f.q.value] = new FormData(f); });
      root().replaceChildren(...fresh.childNodes);
      if (own) document.getElementById('own').value = own;
      root().querySelectorAll('form[data-score]').forEach(f => { const n = notes[f.q.value]; if (n) { f.dataset.dirty = 1; for (const [k, v] of n) { const x = f.elements[k]; if (x) x.value = v; } } if (open && f.q.value === open.q.value && at) f.elements[at]?.focus?.(); });
      setup(); document.getElementById('livetext')?.focus();
    } finally { busy = false; if (again) { again = false; swap(); } }
  };
  setInterval(() => { const t = root()?.querySelector('.time'); if (!t) return; const s = Math.max(0, Math.floor(Date.now() / 1000 + skew - t.dataset.since)); t.textContent = Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0'); t.classList.toggle('over', s > +t.dataset.limit); }, 500);
  document.addEventListener('change', e => { const f = e.target.closest('form[data-score]'); if (f) { f.dataset.dirty = 1; if (e.target.type === 'radio') f.requestSubmit(); } });
  document.addEventListener('submit', async e => {
    const f = e.target; if (e.defaultPrevented || !f.action.includes(path + '/') || f.action.endsWith('/end')) return;
    e.preventDefault(); const b = new URLSearchParams(new FormData(f, e.submitter)); b.set('quiet', '1');
    const say = f.querySelector('[role=status]');
    try { const r = await fetch(f.action, { method: 'POST', body: b }); if (!r.ok) throw 0; if (r.redirected) { const m = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('.flash'); if (m) { alert(m.textContent); swap(); return; } } delete f.dataset.dirty; if (say) say.textContent = 'Saved'; if (f.elements.own) f.reset(); if (!f.matches('[data-score]')) swap(); } catch { if (say) say.textContent = 'Not saved, try again'; document.body.classList.add('offline'); }
  });
  const es = new EventSource(path + '/events'); let first = true;
  es.addEventListener('open', () => { document.body.classList.remove('offline'); if (!first) swap(); first = false; });
  es.addEventListener('state', swap);
  es.addEventListener('draft', e => { const d = JSON.parse(e.data), t = document.getElementById('typing'); if (t) t.textContent = d.text; });
  addEventListener('pagehide', () => es.close());
  setup(); setTimeout(swap, 400);
})();
