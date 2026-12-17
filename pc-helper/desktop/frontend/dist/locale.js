// Translate interface copy only. Never scan rendered chat or player data.
(() => {
  "use strict";
  const languages = [
    ["de", "Deutsch", "de-DE"], ["en", "English", "en-GB"],
    ["pl", "Polski", "pl-PL"], ["es", "Español", "es-ES"], ["fr", "Français", "fr-FR"]
  ];
  const key = "bng.desktop.language";
  let index = 0;
  try {
    const saved = localStorage.getItem(key);
    index = Math.max(0, languages.findIndex(([code]) => code === saved));
  } catch { /* A fresh or locked profile starts in German. */ }
  const [lang,, locale] = languages[index];
  document.documentElement.lang = lang;
  const plurals = new Intl.PluralRules(locale);
  const forms = window.BngCountForms[lang];
  delete window.BngCountForms;
  function count(value, unit) {
    const words = forms[unit];
    return value + " " + (words[plurals.select(value)] || words.other);
  }
  const catalog = new Map(), formats = [];
  for (const row of window.BngMessages) {
    const [original] = row;
    catalog.set(original, row[index]);
    // Only format explicitly marked program diagnostics. Captured names
    // remain plain text, even when they look like another catalog entry.
    const parts = original.split(/%(?:\d+)?[sqdvXw]/);
    if (parts.length > 1 && parts.length <= 4 && parts.join("").length >= 6) {
      const escape = s => s.replace(/[.*+?^\x24{}()|[\]\\]/g, "\\$&");
      formats.push([new RegExp("^" + parts.map(escape).join("(.+?)") + "$"), row[index]]);
    }
  }
  formats.sort((a, b) => b[0].source.length - a[0].source.length);
  delete window.BngMessages;
  function text(source, ...values) {
    if (typeof source !== "string") return source;
    const k = source.trim();
    if (!k) return source;
    let translation = catalog.get(k);
    // The desktop sends these two receipt messages as preformatted strings.
    const report = /^(Vom Portal angenommen|Meldung gespeichert, Übertragung ausstehend) · (\d+) Versuch\(e\)$/.exec(k);
    if (report) translation = catalog.get(report[1]) + " · " + count(Number(report[2]), "Versuch");
    if (!translation && index && k.length <= 320) {
      for (const [pattern, template] of formats) {
        const m = pattern.exec(k);
        if (m) { translation = template; values = m.slice(1); break; }
      }
    }
    if (!translation) return source;
    let i = 0;
    if (values.length) translation = translation.replace(/%(?:\d+)?[sqdvXw]/g, match => values[i++] ?? match);
    return source.slice(0, source.length - source.trimStart().length) + translation + source.slice(source.trimEnd().length);
  }

  // IDs are fixed by the original lobby protocol, irrespective of sort order.
  const flags = "- GB AR AU AT BE BR CA HR BA CY CZ DK FI FR GE DE GR HK HU IS IN ID IR IQ IE IL IT JP LI LU MY MT MX MA NL NZ NO PL PT PR RO RU SG ZA ES SE CH TR US".split(" ");
  let regions;
  try { regions = new Intl.DisplayNames([locale], {type: "region"}); } catch {}
  function country(id, fallback) {
    if (!index || !regions || !Number.isInteger(id) || id < 1 || id >= flags.length) return fallback;
    return regions.of(flags[id]) || fallback;
  }

  // This script is deferred, runs once and precedes the first snapshot.
  // The tree at this point contains only our own static HTML.
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (n.data.trim() && !n.parentElement.closest("script,style,textarea")) n.data = text(n.data);
  }
  for (const attr of ["aria-label", "title", "placeholder", "alt"]) {
    for (const el of document.querySelectorAll("[" + attr + "]")) el.setAttribute(attr, text(el.getAttribute(attr)));
  }
  const picker = document.getElementById("desktop-language");
  let busy = () => false, dirty = false;
  for (const [code, name] of languages) {
    const option = new Option(name, code);
    option.lang = code;
    picker.add(option);
  }
  picker.value = lang;
  const syncLanguage = code => window.runtime?.EventsEmit?.("client:language", code);
  syncLanguage(lang);
  document.addEventListener("input", e => { if (e.target !== picker) dirty = true; }, true);
  picker.onchange = () => {
    const next = picker.value;
    picker.value = lang;
    if (next === lang || !languages.some(([code]) => code === next)) return;
    if (busy() || document.querySelector("dialog[open], [aria-busy=true]")) {
      window.alert(text("Wechsle die Sprache nach der laufenden Aktion oder Runde."));
      return;
    }
    if ((dirty || window.LibraryUI?.unsaved?.(document.getElementById("library"))) && !window.confirm(text("Die Ansicht wird neu geladen. Nicht gespeicherte Eingaben gehen verloren. Sprache wechseln?"))) return;
    try {
      localStorage.setItem(key, next);
      if (localStorage.getItem(key) !== next) throw Error();
    } catch {
      window.alert(text("Die Sprache konnte nicht gespeichert werden."));
      return;
    }
    syncLanguage(next);
    location.reload();
  };
  window.BngLocale = Object.freeze({lang, locale, country, text, count, guard(fn) { busy = fn; }});
})();
