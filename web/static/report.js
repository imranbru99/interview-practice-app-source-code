(() => {
  // recordings of a browser do not state their length: jump to the end once, then the player knows it
  const measure = a => { if (a.duration !== Infinity) return; a.addEventListener('durationchange', () => { a.currentTime = 0; }, { once: true }); a.currentTime = 1e7; };
  document.addEventListener('loadedmetadata', e => measure(e.target), true);
  document.querySelectorAll('audio').forEach(a => { if (a.readyState) measure(a); });
  // delegated, because the report replaces its parts while the queue works
  document.addEventListener('click', e => {
    const s = e.target.closest('[data-seek]');
    if (s) { const a = document.getElementById(s.dataset.take); if (a) { a.currentTime = +s.dataset.seek; a.play(); a.scrollIntoView({ behavior: 'smooth', block: 'center' }); } }
    const n = e.target.closest('[data-now]');
    if (n) { const a = document.getElementById(n.dataset.now), t = Math.floor(a?.currentTime || 0); n.previousElementSibling.value = Math.floor(t / 60) + ':' + String(t % 60).padStart(2, '0'); }
    if (e.target.matches('[data-copy]')) e.target.select();
  });
  // text that is marked in an answer goes into the comment form of the same answer
  document.addEventListener('mouseup', () => {
    const sel = getSelection(), t = sel.toString().trim(); if (!t || !sel.anchorNode) return;
    const box = sel.anchorNode.parentElement?.closest('.answer'), art = box?.closest('.qa'); if (!art) return;
    const copy = sel.getRangeAt(0).cloneContents(); copy.querySelectorAll('sup').forEach(x => x.remove());
    const f = art.querySelector('[data-quote]'); if (f) f.value = copy.textContent.trim();
  });
})();
