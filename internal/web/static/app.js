// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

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
  const vorschlaege = [...document.getElementById('orte').options];
  const km = document.getElementById('kilometer');
  let laufend;
  let warte;

  const lade = async () => {
    laufend?.abort();
    laufend = new AbortController();
    const { signal } = laufend;
    let seite;
    try {
      const r = await fetch(antrag.dataset.vorschau, { method: 'POST', body: new URLSearchParams(new FormData(antrag)), signal });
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

  const etappen = document.getElementById('etappen');
  const neuLaden = () => {
    laufend?.abort();
    clearTimeout(warte);
    warte = setTimeout(lade, 150);
  };

  // Bekannte Orte bestimmen Land und Kilometer. Bei einem anderen Ort werden
  // übernommene Vorschläge geleert, damit kein falsches Land stehen bleibt.
  let letzteKm = km.value;
  const uebernimm = (ort) => {
    const land = (ort.closest('.etappe') ?? antrag).querySelector('select.land');
    const treffer = vorschlaege.find((o) => o.value.toLowerCase() === ort.value.trim().toLowerCase());
    if (treffer) land.value = treffer.dataset.land;
    else if (land.dataset.vorschlag === land.value) land.value = '';
    land.dataset.vorschlag = treffer ? land.value : '-';
    if (ort.id !== 'ziel') return;
    if (treffer?.dataset.km) km.value = treffer.dataset.km;
    else if (km.value === letzteKm) km.value = '';
    letzteKm = treffer?.dataset.km ?? '-';
  };
  for (const ort of antrag.querySelectorAll('.ort')) {
    const land = (ort.closest('.etappe') ?? antrag).querySelector('select.land');
    if (vorschlaege.some((o) => o.value === ort.value && o.dataset.land === land.value)) land.dataset.vorschlag = land.value;
  }

  // Die Grenztage wandern mit, solange sie am Rand der Reise liegen.
  for (const [rand, grenze] of [['von-tag', 'ausreise-tag'], ['bis-tag', 'einreise-tag']]) {
    const r = document.getElementById(rand);
    const g = document.getElementById(grenze);
    let vorher = r.value;
    r.addEventListener('input', () => {
      if (g.value === vorher) g.value = r.value;
      vorher = r.value;
    });
  }

  document.getElementById('etappe-neu').addEventListener('click', () => {
    etappen.append(document.getElementById('etappe-leer').content.cloneNode(true));
    const neu = etappen.lastElementChild;
    neu.querySelector('input[type=date]').value = document.getElementById('ausreise-tag').value;
    neu.querySelector('.ort').focus();
    neuLaden();
  });
  etappen.addEventListener('click', (e) => {
    if (!e.target.closest('.entfernen')) return;
    e.target.closest('.etappe').remove();
    document.getElementById('etappe-neu').focus();
    neuLaden();
  });
  antrag.addEventListener('input', (e) => {
    if (e.target.matches('.ort')) uebernimm(e.target);
    neuLaden();
  });
}

// Belegformular: üblichen Steuersatz zur Art vorschlagen, weitere Zeilen.
const positionen = document.getElementById('positionen');
const neuePosition = document.getElementById('position-neu');
if (positionen && neuePosition) {
  const art = document.getElementById('art');
  const waehrung = document.getElementById('waehrung');
  const vorschlag = () => art.selectedOptions[0].dataset.satz;
  let letzter = vorschlag();
  const knoepfe = () => {
    for (const k of positionen.querySelectorAll('.entfernen')) k.hidden = positionen.children.length < 2;
    neuePosition.hidden = positionen.children.length >= 6 || document.getElementById('ausland').checked || waehrung.value !== 'EUR';
  };
  art.addEventListener('change', () => {
    const satz = positionen.querySelector('select');
    if (satz.value === letzter) satz.value = vorschlag();
    letzter = vorschlag();
  });
  neuePosition.addEventListener('click', () => {
    positionen.append(document.getElementById('position-leer').content.cloneNode(true));
    positionen.lastElementChild.querySelector('input').focus();
    knoepfe();
  });
  positionen.addEventListener('click', (e) => {
    if (!e.target.closest('.entfernen')) return;
    e.target.closest('.position').remove();
    neuePosition.focus();
    knoepfe();
  });
  document.getElementById('ausland').addEventListener('change', (e) => {
    const satz = positionen.querySelector('select');
    if (!e.target.checked && satz.value === '0') satz.value = vorschlag();
    knoepfe();
  });
  waehrung.addEventListener('change', knoepfe);
  knoepfe();
}

// Seite mit dem QR-Code: neue Fotos nachladen, bis der Code abläuft.
const eingang = document.getElementById('eingang');
if (eingang) {
  const code = document.getElementById('qr');
  const ende = performance.now() + Number(code.dataset.sekunden) * 1000;
  let bisher = '';
  const frage = async () => {
    const abgelaufen = performance.now() >= ende;
    let gut = false;
    try {
      const r = await fetch(eingang.dataset.quelle);
      // Nach dem Abmelden leitet der Server auf die Anmeldeseite um.
      gut = r.ok && !r.redirected;
      if (gut) {
        const text = await r.text();
        if (text !== bisher) eingang.replaceChildren(...new DOMParser().parseFromString(text, 'text/html').body.childNodes);
        bisher = text;
      }
    } catch { gut = false; }
    document.getElementById('eingang-fehler').hidden = gut;
    if (abgelaufen) {
      code.hidden = true;
      document.getElementById('abgelaufen').hidden = false;
      return;
    }
    setTimeout(frage, 3000);
  };
  frage();
}

// Hochladen am Handy: gleich nach der Auswahl senden. Große Fotos vorher
// verkleinern, das spart Zeit und entfernt Angaben wie den Aufnahmeort.
const hochladen = document.getElementById('hochladen');
if (hochladen) {
  const meldung = hochladen.querySelector('[role=status]');
  const wahl = [...hochladen.querySelectorAll('input[type=file]')];
  hochladen.querySelector('button').hidden = true;

  const verkleinere = async (datei) => {
    if (!datei.type.startsWith('image/')) return datei;
    const bild = await createImageBitmap(datei);
    const teil = Math.min(1, 2400 / Math.max(bild.width, bild.height));
    const flaeche = document.createElement('canvas');
    flaeche.width = Math.round(bild.width * teil);
    flaeche.height = Math.round(bild.height * teil);
    const stift = flaeche.getContext('2d');
    stift.fillStyle = '#fff'; // durchsichtige Stellen würden sonst schwarz
    stift.fillRect(0, 0, flaeche.width, flaeche.height);
    stift.drawImage(bild, 0, 0, flaeche.width, flaeche.height);
    const klein = await new Promise((fertig) => { flaeche.toBlob(fertig, 'image/jpeg', 0.85); });
    return klein ? new File([klein], 'beleg.jpg', { type: 'image/jpeg' }) : datei;
  };

  for (const feld of wahl) {
    feld.addEventListener('change', async () => {
      if (!feld.files.length) return;
      meldung.textContent = 'Wird hochgeladen …';
      let datei = feld.files[0];
      try {
        datei = await verkleinere(datei);
        const liste = new DataTransfer();
        liste.items.add(datei);
        feld.files = liste.files;
      } catch { /* dann eben das Original, der Server prüft es */ }
      if (datei.size > 10 * 1024 * 1024) {
        meldung.textContent = 'Die Datei ist zu groß, höchstens 10 MB sind möglich.';
        feld.value = '';
        return;
      }
      for (const f of wahl) if (f !== feld) f.value = '';
      hochladen.submit();
    });
  }
  // Nach "Zurück" im Browser soll nichts Altes stehen.
  addEventListener('pageshow', (e) => { if (e.persisted) { hochladen.reset(); meldung.textContent = ''; } });
}
