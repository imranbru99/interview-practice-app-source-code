// Dictation with the speech recognition of the browser. Adds finished sentences to a text field.
window.dictation = (button, field, lang, onText) => {
  const Rec = window.SpeechRecognition || window.webkitSpeechRecognition;
  if (!button || !field || !Rec) return { stop() {} };
  button.hidden = false;
  let rec = null, want = false;
  const label = () => { button.textContent = want ? 'Stop dictation' : 'Dictate'; button.setAttribute('aria-pressed', want); };
  const start = () => {
    rec = new Rec(); rec.lang = lang; rec.continuous = true; rec.interimResults = false;
    rec.onresult = e => {
      for (let i = e.resultIndex; i < e.results.length; i++) if (e.results[i].isFinal) {
        const t = e.results[i][0].transcript.trim();
        if (t) { field.value = (field.value.trimEnd() + ' ' + t).trimStart(); onText(); }
      }
    };
    rec.onerror = e => { if (e.error === 'not-allowed' || e.error === 'service-not-allowed' || e.error === 'audio-capture') { want = false; label(); alert('The browser did not allow dictation. You can type or record instead.'); } };
    rec.onend = () => { if (want) try { rec.start(); } catch { want = false; label(); } }; // some browsers stop after a pause
    rec.start();
  };
  button.onclick = () => { want = !want; label(); if (want) start(); else rec?.stop(); };
  return { stop() { want = false; label(); rec?.stop(); } };
};
