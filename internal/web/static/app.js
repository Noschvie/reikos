// Nur Komfort: Beträge neu laden und hell/dunkel umschalten.
// Gerechnet wird ausschließlich auf dem Server.
const wurzel = document.documentElement;
const schalter = document.getElementById('thema');
const beschrifte = () => { schalter.textContent = wurzel.classList.contains('dunkel') ? 'Hell' : 'Dunkel'; };
schalter.hidden = false;
beschrifte();
schalter.addEventListener('click', () => {
  const dunkel = wurzel.classList.toggle('dunkel');
  document.cookie = `thema=${dunkel ? 'dunkel' : 'hell'}; path=/; max-age=31536000; samesite=lax`;
  beschrifte();
});

const antrag = document.getElementById('antrag');
if (antrag) {
  const ziel = document.getElementById('ziel');
  const km = document.getElementById('kilometer');
  let laufend;
  let warte;

  const lade = async () => {
    laufend?.abort();
    laufend = new AbortController();
    const { signal } = laufend;
    let seite;
    try {
      const r = await fetch('/reisen/vorschau', { method: 'POST', body: new URLSearchParams(new FormData(antrag)), signal });
      if (!r.ok) throw new Error(r.status === 401 ? 'Du bist nicht mehr angemeldet. Melde dich in einem neuen Tab an, dann geht es hier weiter.' : 'Der Server antwortet nicht. Die Beträge sind nicht aktuell.');
      seite = new DOMParser().parseFromString(await r.text(), 'text/html');
    } catch (e) {
      if (e.name === 'AbortError') return;
      const meldung = document.getElementById('meldung');
      meldung.hidden = false;
      meldung.innerHTML = '<div class="hinweis fehler" role="alert"><span></span></div>';
      // Ohne Verbindung meldet fetch einen TypeError mit englischem Text.
      meldung.querySelector('span').textContent = e instanceof TypeError ? 'Der Server antwortet nicht. Die Beträge sind nicht aktuell.' : e.message;
      return;
    }
    if (signal.aborted) return;
    const gerechnet = seite.getElementById('tage') !== null;
    const aktiv = document.activeElement?.id;
    for (const id of ['titel', 'meldung', 'kacheln', 'tage']) {
      const neu = seite.getElementById(id);
      if (neu) document.getElementById(id).replaceWith(neu);
    }
    // Bei ungültigen Zeiten bleibt der Plan verborgen, die Haken gehen nicht verloren.
    document.getElementById('tage').hidden = !gerechnet;
    if (aktiv && document.activeElement?.id !== aktiv) document.getElementById(aktiv)?.focus();
  };

  ziel.addEventListener('change', () => { km.value = ziel.selectedOptions[0].dataset.km; });
  antrag.addEventListener('input', () => {
    laufend?.abort();
    clearTimeout(warte);
    warte = setTimeout(lade, 150);
  });
}
